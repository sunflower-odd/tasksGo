package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"ledger/internal/domain"
)

const reportTestOwnerID int64 = 17

type reportExpenses struct {
	domain.ExpenseRepository
	totals func(context.Context, int64, string, string) (map[string]float64, error)
}

func (r reportExpenses) TotalsByCategory(ctx context.Context, ownerID int64, from, to string) (map[string]float64, error) {
	return r.totals(ctx, ownerID, from, to)
}

func TestReportQueriesTotalsOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	calls := 0
	repo := reportExpenses{
		totals: func(received context.Context, ownerID int64, from, to string) (map[string]float64, error) {
			calls++
			if received != ctx || ownerID != reportTestOwnerID || from != "2026-10-01" || to != "2026-10-31" {
				t.Error("unexpected query arguments")
			}
			return map[string]float64{"food": 125.5, "transport": 40}, nil
		},
	}
	report, err := New(nil, repo, nil, nil).GetReportSummary(ctx, reportTestOwnerID, "2026-10-01", "2026-10-31")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected one totals query, got %d", calls)
	}
	if len(report.Totals) != 2 || report.Totals["food"] != 125.5 || report.Totals["transport"] != 40 {
		t.Fatalf("unexpected totals: %v", report.Totals)
	}
}

func TestReportReturnsCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	repo := reportExpenses{
		totals: func(ctx context.Context, _ int64, _, _ string) (map[string]float64, error) {
			cancel()
			return nil, ctx.Err()
		},
	}
	_, err := New(nil, repo, nil, nil).GetReportSummary(ctx, reportTestOwnerID, "2026-10-01", "2026-10-31")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestReportReturnsRepositoryError(t *testing.T) {
	want := errors.New("database unavailable")
	repo := reportExpenses{
		totals: func(context.Context, int64, string, string) (map[string]float64, error) {
			return nil, want
		},
	}
	_, err := New(nil, repo, nil, nil).GetReportSummary(context.Background(), reportTestOwnerID, "2026-10-01", "2026-10-31")
	if !errors.Is(err, want) {
		t.Fatalf("expected repository error, got %v", err)
	}
}

func TestReportWithoutCategories(t *testing.T) {
	repo := reportExpenses{
		totals: func(context.Context, int64, string, string) (map[string]float64, error) {
			return map[string]float64{}, nil
		},
	}
	report, err := New(nil, repo, nil, nil).GetReportSummary(context.Background(), reportTestOwnerID, "2026-10-01", "2026-10-31")
	if err != nil || report.Totals == nil || len(report.Totals) != 0 {
		t.Fatalf("expected empty totals, got %+v, %v", report, err)
	}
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
			repo := reportExpenses{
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
				_, err := New(nil, repo, nil, nil).GetReportSummary(ctx, reportTestOwnerID, "2026-10-01", "2026-10-31")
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
