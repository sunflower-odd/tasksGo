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

type ReportCache interface {
	Get(ctx context.Context, ownerID int64, from, to string) (Report, bool)
	Set(ctx context.Context, ownerID int64, report Report)
	DeleteReports(ctx context.Context, ownerID int64)
}
