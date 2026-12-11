package pg

import (
	"context"
	"database/sql"
	"fmt"

	"ledger/internal/domain"
)

type rowsQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type ReportRepo struct {
	db *sql.DB
}

func NewReportRepo(db *sql.DB) *ReportRepo {
	return &ReportRepo{db: db}
}

func (r *ReportRepo) Version(ctx context.Context, ownerID int64) (int64, error) {
	return reportVersion(ctx, r.db, ownerID)
}

func reportVersion(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, ownerID int64) (int64, error) {
	var version int64
	err := db.QueryRowContext(ctx,
		"SELECT COALESCE((SELECT version FROM report_versions WHERE owner_id=$1), 0)", ownerID,
	).Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("read report version: %w", err)
	}
	return version, nil
}

func (r *ReportRepo) Snapshot(ctx context.Context, ownerID int64, from, to string) (domain.ReportSnapshot, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return domain.ReportSnapshot{}, fmt.Errorf("begin report snapshot: %w", err)
	}
	defer tx.Rollback()

	version, err := reportVersion(ctx, tx, ownerID)
	if err != nil {
		return domain.ReportSnapshot{}, err
	}
	totals, err := totalsByCategory(ctx, tx, ownerID, from, to)
	if err != nil {
		return domain.ReportSnapshot{}, err
	}
	budgets, err := listBudgets(ctx, tx, ownerID)
	if err != nil {
		return domain.ReportSnapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ReportSnapshot{}, fmt.Errorf("finish report snapshot: %w", err)
	}
	return domain.ReportSnapshot{Version: version, Totals: totals, Budgets: budgets}, nil
}
