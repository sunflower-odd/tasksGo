package domain

import (
	"context"
	"errors"
)

type Transaction struct {
	ID          int
	Amount      float64
	Category    string
	Description string
	Date        string
}

type ExpenseRepository interface {
	List(ctx context.Context, ownerID int64) ([]Transaction, error)
	Add(ctx context.Context, ownerID int64, tx Transaction) (int, error)
	SumByCategory(ctx context.Context, ownerID int64, category string) (float64, error)
	TotalsByCategory(ctx context.Context, ownerID int64, from, to string) (map[string]float64, error)
}

func (tx Transaction) Validate() error {
	if tx.Amount <= 0 {
		return errors.New("amount must be greater than 0!")
	}

	if tx.Category == "" {
		return errors.New("category should not be empty")
	}

	return nil

}
