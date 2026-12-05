package cache

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ledger/internal/domain"
)

func redisForTest(t *testing.T) (*redis.Client, context.Context) {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR is required for tests against Redis")
	}
	client := redis.NewClient(&redis.Options{Addr: addr, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	require.NoError(t, client.Ping(ctx).Err())
	return client, ctx
}

func checkCacheTTL(t *testing.T, ctx context.Context, client *redis.Client, key string) {
	t.Helper()
	ttl, err := client.PTTL(ctx, key).Result()
	require.NoError(t, err)
	require.Greater(t, ttl, 25*time.Second)
	require.LessOrEqual(t, ttl, 30*time.Second)
}

func TestReportCacheRoundTripTTLAndOwnerDeletion(t *testing.T) {
	client, ctx := redisForTest(t)
	reports := NewReportCache(client)
	firstOwner := time.Now().UnixNano()
	secondOwner := firstOwner + 1
	t.Cleanup(func() {
		reports.DeleteReports(context.Background(), firstOwner)
		reports.DeleteReports(context.Background(), secondOwner)
	})

	first := domain.Report{StartDate: "2026-10-01", EndDate: "2026-10-31", Totals: map[string]float64{"food": 60}, TotalExpenses: 60, Categories: map[string]domain.CategoryBudget{"food": {}}}
	otherPeriod := domain.Report{StartDate: "2026-10-01", EndDate: "2026-12-31", Totals: map[string]float64{"food": 70}, TotalExpenses: 70, Categories: map[string]domain.CategoryBudget{"food": {}}}
	second := domain.Report{StartDate: first.StartDate, EndDate: first.EndDate, Totals: map[string]float64{"food": 90}, TotalExpenses: 90, Categories: map[string]domain.CategoryBudget{"food": {}}}
	legacyKey := reportKeyPrefix(firstOwner) + first.StartDate + ":" + first.EndDate
	require.NoError(t, client.Set(ctx, legacyKey, `{"from":"2026-10-01","to":"2026-10-31","totals":{"food":60}}`, reportCacheTTL).Err())
	_, found := reports.Get(ctx, firstOwner, first.StartDate, first.EndDate)
	require.False(t, found)

	reports.Set(ctx, firstOwner, first)
	reports.Set(ctx, firstOwner, otherPeriod)
	reports.Set(ctx, secondOwner, second)
	for _, entry := range []struct {
		ownerID int64
		report  domain.Report
	}{{firstOwner, first}, {firstOwner, otherPeriod}, {secondOwner, second}} {
		got, found := reports.Get(ctx, entry.ownerID, entry.report.StartDate, entry.report.EndDate)
		require.True(t, found)
		require.Equal(t, entry.report, got)
		key := fmt.Sprintf("report:summary:owner:%d:%s:%s", entry.ownerID, entry.report.StartDate, entry.report.EndDate)
		checkCacheTTL(t, ctx, client, key)
	}

	reports.DeleteReports(ctx, firstOwner)
	_, found = reports.Get(ctx, firstOwner, first.StartDate, first.EndDate)
	require.False(t, found)
	_, found = reports.Get(ctx, firstOwner, otherPeriod.StartDate, otherPeriod.EndDate)
	require.False(t, found)
	got, found := reports.Get(ctx, secondOwner, second.StartDate, second.EndDate)
	require.True(t, found)
	require.Equal(t, second, got)
}

func TestBudgetCacheRoundTripTTLAndOwnerDeletion(t *testing.T) {
	client, ctx := redisForTest(t)
	budgets := NewBudgetCache(client)
	firstOwner := time.Now().UnixNano()
	secondOwner := firstOwner + 1
	t.Cleanup(func() {
		budgets.DeleteBudgets(context.Background(), firstOwner)
		budgets.DeleteBudgets(context.Background(), secondOwner)
	})

	first := []domain.Budget{{Category: "food", Limit: 100}}
	second := []domain.Budget{{Category: "food", Limit: 200}}
	_, found := budgets.GetBudgets(ctx, firstOwner)
	require.False(t, found)

	budgets.SetBudgets(ctx, firstOwner, first)
	budgets.SetBudgets(ctx, secondOwner, second)
	got, found := budgets.GetBudgets(ctx, firstOwner)
	require.True(t, found)
	require.Equal(t, first, got)
	checkCacheTTL(t, ctx, client, fmt.Sprintf("budgets:owner:%d", firstOwner))
	checkCacheTTL(t, ctx, client, fmt.Sprintf("budgets:owner:%d", secondOwner))

	budgets.DeleteBudgets(ctx, firstOwner)
	_, found = budgets.GetBudgets(ctx, firstOwner)
	require.False(t, found)
	got, found = budgets.GetBudgets(ctx, secondOwner)
	require.True(t, found)
	require.Equal(t, second, got)
}
