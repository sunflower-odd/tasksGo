package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"ledger/internal/domain"
)

type BudgetRepo struct {
	db *sql.DB
}

func NewBudgetRepo(db *sql.DB) *BudgetRepo {
	return &BudgetRepo{db: db}
}

func (r *BudgetRepo) GetByCategory(ctx context.Context, ownerID int64, category string) (domain.Budget, error) {
	b := domain.Budget{Category: category}
	err := r.db.QueryRowContext(ctx,
		"SELECT limit_amount FROM budgets WHERE owner_id=$1 AND category=$2", ownerID, category,
	).Scan(&b.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Budget{}, domain.ErrBudgetNotFound
	}
	if err != nil {
		return domain.Budget{}, fmt.Errorf("get budget %q: %w", category, err)
	}
	return b, nil
}

func (r *BudgetRepo) List(ctx context.Context, ownerID int64) ([]domain.Budget, error) {
	return listBudgets(ctx, r.db, ownerID)
}

func listBudgets(ctx context.Context, db rowsQuerier, ownerID int64) ([]domain.Budget, error) {
	result := []domain.Budget{}

	rows, err := db.QueryContext(ctx, "SELECT category, limit_amount FROM budgets WHERE owner_id=$1 ORDER BY category", ownerID)
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var b domain.Budget
		if err := rows.Scan(&b.Category, &b.Limit); err != nil {
			return nil, fmt.Errorf("scan budget: %w", err)
		}
		result = append(result, b)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}

	return result, nil
}

func (r *BudgetRepo) Upsert(ctx context.Context, ownerID int64, b domain.Budget) error {

	_, err := r.db.ExecContext(ctx,
		"INSERT INTO budgets(owner_id, category, limit_amount) VALUES($1,$2,$3) ON CONFLICT(owner_id, category) DO UPDATE SET limit_amount=EXCLUDED.limit_amount",
		ownerID, b.Category, b.Limit,
	)
	if err != nil {
		return fmt.Errorf("set budget for category %q: %w", b.Category, err)
	}

	return nil
}
