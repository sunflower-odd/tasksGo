package cache

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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

func TestReportCacheRoundTripTTLAndVersionIsolation(t *testing.T) {
	client, ctx := redisForTest(t)
	reports := NewReportCache(client, &Metrics{})
	firstOwner := time.Now().UnixNano()
	secondOwner := firstOwner + 1
	const version int64 = 7

	first := domain.Report{StartDate: "2026-10-01", EndDate: "2026-10-31", Totals: map[string]float64{"food": 60}, TotalExpenses: 60, Categories: map[string]domain.CategoryBudget{"food": {}}}
	otherPeriod := domain.Report{StartDate: "2026-10-01", EndDate: "2026-12-31", Totals: map[string]float64{"food": 70}, TotalExpenses: 70, Categories: map[string]domain.CategoryBudget{"food": {}}}
	second := domain.Report{StartDate: first.StartDate, EndDate: first.EndDate, Totals: map[string]float64{"food": 90}, TotalExpenses: 90, Categories: map[string]domain.CategoryBudget{"food": {}}}
	legacyKey := fmt.Sprintf("report:summary:owner:%d:%s:%s", firstOwner, first.StartDate, first.EndDate)
	require.NoError(t, client.Set(ctx, legacyKey, `{"totals":{"food":60},"categories":{"food":{}}}`, reportCacheTTL).Err())
	_, found := reports.Get(ctx, firstOwner, version, first.StartDate, first.EndDate)
	require.False(t, found)

	reports.Set(ctx, firstOwner, version, first)
	reports.Set(ctx, firstOwner, version, otherPeriod)
	reports.Set(ctx, secondOwner, version, second)
	for _, entry := range []struct {
		ownerID int64
		report  domain.Report
	}{{firstOwner, first}, {firstOwner, otherPeriod}, {secondOwner, second}} {
		got, found := reports.Get(ctx, entry.ownerID, version, entry.report.StartDate, entry.report.EndDate)
		require.True(t, found)
		require.Equal(t, entry.report, got)
		key := fmt.Sprintf("report:summary:v1:owner:%d:v%d:%s:%s", entry.ownerID, version, entry.report.StartDate, entry.report.EndDate)
		checkCacheTTL(t, ctx, client, key)
	}

	_, found = reports.Get(ctx, firstOwner, version+1, first.StartDate, first.EndDate)
	require.False(t, found)
	_, found = reports.Get(ctx, firstOwner, version+1, otherPeriod.StartDate, otherPeriod.EndDate)
	require.False(t, found)
	got, found := reports.Get(ctx, firstOwner, version, first.StartDate, first.EndDate)
	require.True(t, found)
	require.Equal(t, first, got)
}

func TestBudgetCacheRoundTripTTLAndOwnerDeletion(t *testing.T) {
	client, ctx := redisForTest(t)
	budgets := NewBudgetCache(client, &Metrics{})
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

func TestCacheMetrics(t *testing.T) {
	client, ctx := redisForTest(t)
	metrics := &Metrics{}
	reports := NewReportCache(client, metrics)
	budgets := NewBudgetCache(client, metrics)
	ownerID := time.Now().UnixNano()
	const version int64 = 1
	const from, to = "2026-10-01", "2026-10-31"

	_, found := reports.Get(ctx, ownerID, version, from, to)
	require.False(t, found)
	report := domain.Report{StartDate: from, EndDate: to, Categories: map[string]domain.CategoryBudget{}}
	reports.Set(ctx, ownerID, version, report)
	_, found = reports.Get(ctx, ownerID, version, from, to)
	require.True(t, found)
	require.NoError(t, client.Set(ctx, reportKey(ownerID, version, from, to), "invalid JSON", reportCacheTTL).Err())
	_, found = reports.Get(ctx, ownerID, version, from, to)
	require.False(t, found)

	_, found = budgets.GetBudgets(ctx, ownerID)
	require.False(t, found)
	budgetList := []domain.Budget{{Category: "food", Limit: 100}}
	budgets.SetBudgets(ctx, ownerID, budgetList)
	_, found = budgets.GetBudgets(ctx, ownerID)
	require.True(t, found)
	budgets.DeleteBudgets(ctx, ownerID)

	closedClient := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_TEST_ADDR")})
	require.NoError(t, closedClient.Close())
	unavailable := NewBudgetCache(closedClient, metrics)
	_, found = unavailable.GetBudgets(ctx, ownerID)
	require.False(t, found)
	unavailable.SetBudgets(ctx, ownerID, budgetList)
	unavailable.DeleteBudgets(ctx, ownerID)

	response := httptest.NewRecorder()
	metrics.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	require.Equal(t, "application/json", response.Header().Get("Content-Type"))
	require.JSONEq(t, `{
		"report": {"hit": 1, "miss": 1, "error": 1, "write_errors": 0},
		"budget": {"hit": 1, "miss": 1, "error": 1, "write_errors": 1},
		"budget_invalidation_errors": 1
	}`, response.Body.String())
}
