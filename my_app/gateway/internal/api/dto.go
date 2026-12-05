package api

import (
	"time"

	ledgerv1 "gateway/ledger/v1"
)

type CreateTransactionRequest struct {
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

type TransactionResponse struct {
	ID          int64   `json:"id"`
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

type CreateBudgetRequest struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
}

type BudgetResponse struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period"`
}

type ReportSummaryResponse struct {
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

type ImportSummaryResponse struct {
	Accepted int64                 `json:"accepted"`
	Rejected int64                 `json:"rejected"`
	Errors   []ImportErrorResponse `json:"errors"`
}

type ImportErrorResponse struct {
	Index int64  `json:"index"`
	Error string `json:"error"`
}

func (req CreateTransactionRequest) toProto() *ledgerv1.TransactionInput {
	return &ledgerv1.TransactionInput{
		Amount: req.Amount, Category: req.Category, Description: req.Description, Date: req.Date,
	}
}

func transactionFromProto(tx *ledgerv1.Transaction) TransactionResponse {
	return TransactionResponse{
		ID: tx.GetId(), Amount: tx.GetAmount(), Category: tx.GetCategory(),
		Description: tx.GetDescription(), Date: tx.GetDate(),
	}
}

func (req CreateBudgetRequest) toProto() *ledgerv1.CreateBudgetRequest {
	return &ledgerv1.CreateBudgetRequest{
		Category: req.Category, Limit: req.Limit, Period: time.Now().Format("2006/01"),
	}
}

func budgetFromProto(b *ledgerv1.Budget) BudgetResponse {
	return BudgetResponse{Category: b.GetCategory(), Limit: b.GetLimit(), Period: b.GetPeriod()}
}
