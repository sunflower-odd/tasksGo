package domain

import (
	"context"
	"errors"
)

type Report struct {
	StartDate     string                    `json:"from"`
	EndDate       string                    `json:"to"`
	Totals        map[string]float64        `json:"totals"`
	TotalExpenses float64                   `json:"total_expenses"`
	Categories    map[string]CategoryBudget `json:"categories"`
}

type CategoryBudget struct {
	BudgetLimit       *float64 `json:"budget_limit"`
	BudgetUsedPercent *float64 `json:"budget_used_percent"`
}

var ErrInvalidPeriod = errors.New("invalid report period")

type ReportSnapshot struct {
	Version int64
	Totals  map[string]float64
	Budgets []Budget
}

type ReportRepository interface {
	Version(ctx context.Context, ownerID int64) (int64, error)
	Snapshot(ctx context.Context, ownerID int64, from, to string) (ReportSnapshot, error)
}

type ReportCache interface {
	Get(ctx context.Context, ownerID, version int64, from, to string) (Report, bool)
	Set(ctx context.Context, ownerID, version int64, report Report)
}
