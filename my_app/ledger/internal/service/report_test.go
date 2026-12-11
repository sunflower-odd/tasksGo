package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	rediscache "ledger/internal/cache"
	"ledger/internal/domain"
)

const reportTestOwnerID int64 = 17

type reportRepoStub struct {
	version int64
	totals  func(context.Context, int64, string, string) (map[string]float64, error)
	budgets []domain.Budget
}

func (r reportRepoStub) Version(context.Context, int64) (int64, error) {
	return r.version, nil
}

func (r reportRepoStub) Snapshot(ctx context.Context, ownerID int64, from, to string) (domain.ReportSnapshot, error) {
	totals, err := r.totals(ctx, ownerID, from, to)
	return domain.ReportSnapshot{Version: r.version, Totals: totals, Budgets: r.budgets}, err
}

type reportCacheStub struct {
	get func(context.Context, int64, int64, string, string) (domain.Report, bool)
	set func(context.Context, int64, int64, domain.Report)
}

func (c reportCacheStub) Get(ctx context.Context, ownerID, version int64, from, to string) (domain.Report, bool) {
	return c.get(ctx, ownerID, version, from, to)
}

func (c reportCacheStub) Set(ctx context.Context, ownerID, version int64, report domain.Report) {
	c.set(ctx, ownerID, version, report)
}

func TestReportCacheHitSkipsSnapshot(t *testing.T) {
	ctx := t.Context()
	want := domain.Report{StartDate: "2026-10-01", EndDate: "2026-10-31", Totals: map[string]float64{"food": 60}}
	reports := reportCacheStub{
		get: func(received context.Context, ownerID, version int64, from, to string) (domain.Report, bool) {
			require.True(t, received == ctx, "expected the request context")
			require.Equal(t, reportTestOwnerID, ownerID)
			require.Equal(t, int64(7), version)
			require.Equal(t, want.StartDate, from)
			require.Equal(t, want.EndDate, to)
			return want, true
		},
		set: func(context.Context, int64, int64, domain.Report) {
			t.Error("cache hit should not write to Redis")
		},
	}
	repo := reportRepoStub{
		version: 7,
		totals: func(context.Context, int64, string, string) (map[string]float64, error) {
			t.Error("cache hit should not load a report snapshot")
			return nil, nil
		},
	}

	got, err := New(nil, nil, repo, reports, nil).GetReportSummary(ctx, reportTestOwnerID, want.StartDate, want.EndDate)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestReportCacheMissLoadsAndStoresReport(t *testing.T) {
	ctx := t.Context()
	limit, percent := 120.0, 62.5
	want := domain.Report{
		StartDate: "2026-10-01", EndDate: "2026-10-31",
		Totals: map[string]float64{"food": 75, "travel": 25}, TotalExpenses: 100,
		Categories: map[string]domain.CategoryBudget{
			"food": {BudgetLimit: &limit, BudgetUsedPercent: &percent}, "travel": {},
		},
	}
	reads := 0
	writes := 0
	reports := reportCacheStub{
		get: func(context.Context, int64, int64, string, string) (domain.Report, bool) {
			return domain.Report{}, false
		},
		set: func(received context.Context, ownerID, version int64, report domain.Report) {
			writes++
			require.True(t, received == ctx, "expected the request context")
			require.Equal(t, reportTestOwnerID, ownerID)
			require.Equal(t, int64(7), version)
			require.Equal(t, want, report)
		},
	}
	repo := reportRepoStub{
		version: 7,
		totals: func(received context.Context, ownerID int64, from, to string) (map[string]float64, error) {
			reads++
			require.True(t, received == ctx, "expected the request context")
			require.Equal(t, reportTestOwnerID, ownerID)
			require.Equal(t, want.StartDate, from)
			require.Equal(t, want.EndDate, to)
			return want.Totals, nil
		},
	}

	repo.budgets = []domain.Budget{{Category: "food", Limit: limit}}
	got, err := New(nil, nil, repo, reports, nil).GetReportSummary(ctx, reportTestOwnerID, want.StartDate, want.EndDate)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 1, reads)
	require.Equal(t, 1, writes)
}

func TestReportFallsBackWhenRedisIsUnavailable(t *testing.T) {
	ctx := t.Context()
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379"})
	require.NoError(t, client.Close())
	want := domain.Report{
		StartDate: "2026-10-01", EndDate: "2026-10-31", Totals: map[string]float64{"food": 90},
		TotalExpenses: 90, Categories: map[string]domain.CategoryBudget{"food": {}},
	}
	reads := 0
	repo := reportRepoStub{
		totals: func(received context.Context, _ int64, _, _ string) (map[string]float64, error) {
			reads++
			require.True(t, received == ctx, "expected the request context")
			return want.Totals, nil
		},
	}

	svc := New(nil, nil, repo, rediscache.NewReportCache(client, &rediscache.Metrics{}), nil)
	got, err := svc.GetReportSummary(ctx, reportTestOwnerID, want.StartDate, want.EndDate)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 1, reads)
}

func TestReportWithoutCacheUsesRepository(t *testing.T) {
	want := domain.Report{
		StartDate: "2026-10-01", EndDate: "2026-10-31", Totals: map[string]float64{"food": 125.5},
		TotalExpenses: 125.5, Categories: map[string]domain.CategoryBudget{"food": {}},
	}
	repo := reportRepoStub{
		totals: func(context.Context, int64, string, string) (map[string]float64, error) {
			return want.Totals, nil
		},
	}
	got, err := New(nil, nil, repo, nil, nil).GetReportSummary(t.Context(), reportTestOwnerID, want.StartDate, want.EndDate)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestReportReturnsCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	repo := reportRepoStub{
		totals: func(ctx context.Context, _ int64, _, _ string) (map[string]float64, error) {
			cancel()
			return nil, ctx.Err()
		},
	}
	_, err := New(nil, nil, repo, nil, nil).GetReportSummary(ctx, reportTestOwnerID, "2026-10-01", "2026-10-31")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestReportReturnsRepositoryError(t *testing.T) {
	want := errors.New("database unavailable")
	repo := reportRepoStub{
		totals: func(context.Context, int64, string, string) (map[string]float64, error) {
			return nil, want
		},
	}
	_, err := New(nil, nil, repo, nil, nil).GetReportSummary(context.Background(), reportTestOwnerID, "2026-10-01", "2026-10-31")
	if !errors.Is(err, want) {
		t.Fatalf("expected repository error, got %v", err)
	}
}

func TestReportWithoutCategories(t *testing.T) {
	repo := reportRepoStub{
		totals: func(context.Context, int64, string, string) (map[string]float64, error) {
			return map[string]float64{}, nil
		},
	}
	report, err := New(nil, nil, repo, nil, nil).GetReportSummary(t.Context(), reportTestOwnerID, "2026-10-01", "2026-10-31")
	require.NoError(t, err)
	require.Equal(t, map[string]float64{}, report.Totals)
	require.Equal(t, map[string]domain.CategoryBudget{}, report.Categories)
	require.Zero(t, report.TotalExpenses)
}

func TestReportHeartbeatStops(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{
		{name: "completed"},
		{name: "canceled", err: context.Canceled},
		{name: "failed", err: errors.New("database unavailable")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			messages := make(heartbeatLog, 32)
			previousOutput := log.Writer()
			log.SetOutput(messages)
			t.Cleanup(func() { log.SetOutput(previousOutput) })
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			release := make(chan struct{})
			repo := reportRepoStub{
				totals: func(ctx context.Context, _ int64, _, _ string) (map[string]float64, error) {
					select {
					case <-release:
						return map[string]float64{"food": 10}, tt.err
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				},
			}
			finished := make(chan error, 1)
			go func() {
				_, err := New(nil, nil, repo, nil, nil).GetReportSummary(ctx, reportTestOwnerID, "2026-10-01", "2026-10-31")
				finished <- err
			}()
			select {
			case msg := <-messages:
				if !strings.Contains(msg, "report calculation in progress") {
					t.Fatalf("unexpected heartbeat: %s", msg)
				}
			case <-ctx.Done():
				t.Fatal("heartbeat did not log during calculation")
			}
			if tt.err == context.Canceled {
				cancel()
			} else {
				close(release)
			}
			select {
			case err := <-finished:
				if !errors.Is(err, tt.err) {
					t.Fatalf("expected %v, got %v", tt.err, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("calculation did not finish")
			}
			for len(messages) > 0 {
				<-messages
			}
			select {
			case msg := <-messages:
				t.Fatalf("heartbeat continued after calculation: %s", msg)
			case <-time.After(600 * time.Millisecond):
			}
		})
	}
}

type heartbeatLog chan string

func (messages heartbeatLog) Write(p []byte) (int, error) {
	select {
	case messages <- string(p):
	default:
	}
	return len(p), nil
}
