package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ledger/internal/cache"
	"ledger/internal/db"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
)

type delayedReportCache struct {
	domain.ReportCache
	pending chan struct{}
	release chan struct{}
}

func (c delayedReportCache) Set(ctx context.Context, ownerID, version int64, report domain.Report) {
	close(c.pending)
	select {
	case <-c.release:
		c.ReportCache.Set(ctx, ownerID, version, report)
	case <-ctx.Done():
	}
}

type cancelAfterExpenseCommit struct {
	domain.ExpenseRepository
	cancel context.CancelFunc
}

func (r cancelAfterExpenseCommit) Add(ctx context.Context, ownerID int64, expense domain.Transaction) (int, error) {
	id, err := r.ExpenseRepository.Add(ctx, ownerID, expense)
	if err == nil {
		r.cancel()
	}
	return id, err
}

func TestReportVersionAcrossLedgerInstances(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("DATABASE_URL and REDIS_TEST_ADDR are required")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	firstDB, err := db.Connect(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = firstDB.Close() })
	secondDB, err := db.Connect(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = secondDB.Close() })
	client := redis.NewClient(&redis.Options{Addr: addr, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Ping(ctx).Err())

	ownerID := time.Now().UnixNano()
	t.Cleanup(func() {
		_, _ = secondDB.Exec("DELETE FROM expenses WHERE owner_id=$1", ownerID)
		_, _ = secondDB.Exec("DELETE FROM budgets WHERE owner_id=$1", ownerID)
		_, _ = secondDB.Exec("DELETE FROM report_versions WHERE owner_id=$1", ownerID)
	})
	redisReports := cache.NewReportCache(client, &cache.Metrics{})
	delayed := delayedReportCache{
		ReportCache: redisReports,
		pending:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	first := New(pg.NewBudgetRepo(firstDB), pg.NewExpenseRepo(firstDB), pg.NewReportRepo(firstDB), delayed, nil)
	secondReports := pg.NewReportRepo(secondDB)
	secondBudgets, secondExpenses := pg.NewBudgetRepo(secondDB), pg.NewExpenseRepo(secondDB)
	second := New(secondBudgets, secondExpenses, secondReports, redisReports, nil)
	const from, to = "2026-10-01", "2026-10-31"
	expense := domain.Transaction{Category: "food", Amount: 10, Date: from}
	_, err = second.AddTransaction(ctx, ownerID, expense)
	require.NoError(t, err)
	initialVersion, err := secondReports.Version(ctx, ownerID)
	require.NoError(t, err)

	finished := make(chan error, 1)
	go func() {
		_, err := first.GetReportSummary(ctx, ownerID, from, to)
		finished <- err
	}()
	select {
	case <-delayed.pending:
	case err := <-finished:
		t.Fatalf("report returned before writing to Redis: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.NoError(t, second.SetBudget(ctx, ownerID, domain.Budget{Category: "food", Limit: 100}))
	require.NoError(t, second.SetBudget(ctx, ownerID, domain.Budget{Category: "food", Limit: 125}))
	report, err := second.GetReportSummary(ctx, ownerID, from, to)
	require.NoError(t, err)
	require.NotNil(t, report.Categories["food"].BudgetLimit)
	require.Equal(t, 125.0, *report.Categories["food"].BudgetLimit)

	close(delayed.release)
	require.NoError(t, <-finished)
	cached, err := second.GetReportSummary(ctx, ownerID, from, to)
	require.NoError(t, err)
	require.Equal(t, report, cached)

	version, err := secondReports.Version(ctx, ownerID)
	require.NoError(t, err)
	require.Equal(t, initialVersion+2, version)
	oldReport, found := redisReports.Get(ctx, ownerID, initialVersion, from, to)
	require.True(t, found)
	require.Nil(t, oldReport.Categories["food"].BudgetLimit)
	currentReport, found := redisReports.Get(ctx, ownerID, version, from, to)
	require.True(t, found)
	require.Equal(t, report, currentReport)

	importCtx, cancelImport := context.WithCancel(ctx)
	defer cancelImport()
	importer := New(secondBudgets, cancelAfterExpenseCommit{secondExpenses, cancelImport}, secondReports, redisReports, nil)
	summary, err := importer.ImportTransactions(importCtx, ownerID, []domain.Transaction{expense, expense}, 1)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, summary.Accepted)
	newVersion, err := secondReports.Version(ctx, ownerID)
	require.NoError(t, err)
	require.Equal(t, version+1, newVersion)
	report, err = second.GetReportSummary(ctx, ownerID, from, to)
	require.NoError(t, err)
	require.Equal(t, 20.0, report.TotalExpenses)
}
