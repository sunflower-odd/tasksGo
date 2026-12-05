package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	"ledger/internal/domain"
)

type FinanceService interface {
	SetBudget(ctx context.Context, ownerID int64, b domain.Budget) error
	ListBudgets(ctx context.Context, ownerID int64) ([]domain.Budget, error)
	AddTransaction(ctx context.Context, ownerID int64, tx domain.Transaction) (domain.Transaction, error)
	ListTransactions(ctx context.Context, ownerID int64) ([]domain.Transaction, error)
	GetReportSummary(ctx context.Context, ownerID int64, from, to string) (domain.Report, error)
	ImportTransactions(ctx context.Context, ownerID int64, txs []domain.Transaction, workers int) (summary struct {
		Accepted int `json:"accepted"`
		Rejected int `json:"rejected"`
		Errors   []struct {
			Index int    `json:"index"`
			Error string `json:"error"`
		} `json:"errors"`
	}, err error)
}

type financeService struct {
	budgets      domain.BudgetRepository
	expenses     domain.ExpenseRepository
	cacheReports domain.ReportCache
	cacheBudgets domain.BudgetCache
	reportLocks  [64]sync.RWMutex
}

func New(budgets domain.BudgetRepository, expenses domain.ExpenseRepository, reportCache domain.ReportCache, budgetsCache domain.BudgetCache) FinanceService {
	return &financeService{budgets: budgets, expenses: expenses, cacheReports: reportCache, cacheBudgets: budgetsCache}
}

func (s *financeService) reportCacheLock(ownerID int64) *sync.RWMutex {
	return &s.reportLocks[uint64(ownerID)%uint64(len(s.reportLocks))]
}

func (s *financeService) invalidateReports(ctx context.Context, ownerID int64) {
	if s.cacheReports != nil {
		lock := s.reportCacheLock(ownerID)
		lock.Lock()
		defer lock.Unlock()
		s.cacheReports.DeleteReports(context.WithoutCancel(ctx), ownerID)
	}
}

func (s *financeService) GetReportSummary(ctx context.Context, ownerID int64, from string, to string) (domain.Report, error) {
	fromDate, err := time.Parse("2006-01-02", from)
	if err != nil {
		return domain.Report{}, fmt.Errorf("%w: start date must be YYYY-MM-DD", domain.ErrInvalidPeriod)
	}

	toDate, err := time.Parse("2006-01-02", to)
	if err != nil {
		return domain.Report{}, fmt.Errorf("%w: end date must be YYYY-MM-DD", domain.ErrInvalidPeriod)
	}

	if fromDate.After(toDate) {
		return domain.Report{}, fmt.Errorf("%w: end date earlier than start date of the report", domain.ErrInvalidPeriod)
	}

	if err := ctx.Err(); err != nil {
		return domain.Report{}, err
	}
	if s.cacheReports != nil {
		lock := s.reportCacheLock(ownerID)
		lock.RLock()
		defer lock.RUnlock()
		if report, found := s.cacheReports.Get(ctx, ownerID, from, to); found {
			if err := ctx.Err(); err != nil {
				return domain.Report{}, err
			}
			return report, nil
		}
		if err := ctx.Err(); err != nil {
			return domain.Report{}, err
		}
	}
	// Один heartbeat на весь расчёт; каналы сигнализируют об окончании расчёта и выходе фоновой горутины.
	calculationDone := make(chan struct{})
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(500 * time.Millisecond)
		// Фиксируем остановку тикера до уведомления о завершении heartbeat.
		defer func() {
			ticker.Stop()
			log.Print("report heartbeat stopped")
		}()
		for {
			select {
			case <-ctx.Done():
				log.Printf("report heartbeat canceled via ctx.Done(): %v", ctx.Err())
				return
			case <-calculationDone:
				return
			case <-ticker.C:
				log.Print("report calculation in progress")
			}
		}
	}()

	defer func() {
		close(calculationDone)
		<-heartbeatDone
	}()

	totals, err := s.expenses.TotalsByCategory(ctx, ownerID, from, to)
	if err := ctx.Err(); err != nil {
		return domain.Report{}, err
	}
	if err != nil {
		return domain.Report{}, err
	}

	budgets, err := s.budgets.List(ctx, ownerID)
	if err != nil {
		return domain.Report{}, err
	}
	limits := make(map[string]float64, len(budgets))
	for _, budget := range budgets {
		limits[budget.Category] = budget.Limit
	}

	report := domain.Report{
		StartDate:  from,
		EndDate:    to,
		Totals:     totals,
		Categories: make(map[string]domain.CategoryBudget, len(totals)),
	}
	for category, amount := range totals {
		report.TotalExpenses += amount
		details := domain.CategoryBudget{}
		if limit, found := limits[category]; found {
			percent := math.Round(amount/limit*10000) / 100
			details = domain.CategoryBudget{BudgetLimit: &limit, BudgetUsedPercent: &percent}
		}
		report.Categories[category] = details
	}
	report.TotalExpenses = math.Round(report.TotalExpenses*100) / 100
	if s.cacheReports != nil {
		s.cacheReports.Set(ctx, ownerID, report)
	}
	if err := ctx.Err(); err != nil {
		return domain.Report{}, err
	}
	return report, nil
}

func (s *financeService) SetBudget(ctx context.Context, ownerID int64, b domain.Budget) error {
	if err := b.Validate(); err != nil {
		return err
	}
	if err := s.budgets.Upsert(ctx, ownerID, b); err != nil {
		return err
	}
	if s.cacheBudgets != nil {
		s.cacheBudgets.DeleteBudgets(context.WithoutCancel(ctx), ownerID)
	}
	s.invalidateReports(ctx, ownerID)
	return nil
}

func (s *financeService) ListBudgets(ctx context.Context, ownerID int64) ([]domain.Budget, error) {
	if s.cacheBudgets != nil {
		if budgets, found := s.cacheBudgets.GetBudgets(ctx, ownerID); found {
			if err := ctx.Err(); err != nil {
				return []domain.Budget{}, err
			}
			return budgets, nil
		}
	}

	budgets, err := s.budgets.List(ctx, ownerID)
	if err != nil {
		return nil, err
	}

	if s.cacheBudgets != nil {
		s.cacheBudgets.SetBudgets(ctx, ownerID, budgets)
	}

	return budgets, nil
}

func (s *financeService) ListTransactions(ctx context.Context, ownerID int64) ([]domain.Transaction, error) {
	return s.expenses.List(ctx, ownerID)
}

func (s *financeService) ImportTransactions(ctx context.Context, ownerID int64, txs []domain.Transaction, workers int) (summary struct {
	Accepted int `json:"accepted"`
	Rejected int `json:"rejected"`
	Errors   []struct {
		Index int    `json:"index"`
		Error string `json:"error"`
	} `json:"errors"`
}, err error) {
	type itemError = struct {
		Index int    `json:"index"`
		Error string `json:"error"`
	}
	summary.Errors = []itemError{}

	if ctx.Err() != nil || len(txs) == 0 {
		return summary, ctx.Err()
	}

	// Конвейер Ledger
	type job struct {
		index int
		tx    domain.Transaction
		slot  chan struct{}
	}
	type result struct {
		index int
		err   error
	}
	jobs := make(chan job)
	results := make(chan result)

	// Потокобезопасный процесс
	collected := make(chan struct{})
	var summaryMu sync.Mutex

	// WaitGroup и коллектор
	// Собираем результаты воркеров, обновляем счётчики и сохраняем ошибки с индексами.
	go func() {
		for outcome := range results {
			summaryMu.Lock()
			if outcome.err == nil {
				summary.Accepted++
			} else {
				summary.Rejected++
				summary.Errors = append(summary.Errors, itemError{Index: outcome.index, Error: outcome.err.Error()})
			}
			summaryMu.Unlock()
		}
		close(collected)
	}()
	// Запускаем воркеры и отслеживаем их завершение через WaitGroup
	var wg sync.WaitGroup
	for range min(workers, len(txs)) {
		wg.Go(func() {
			for task := range jobs {
				// Контекст и отмена
				select {
				case <-ctx.Done():
					return
				case task.slot <- struct{}{}:
				}
				err := ctx.Err()
				if err == nil {
					_, err = s.AddTransaction(ctx, ownerID, task.tx)
				}
				<-task.slot
				if err != nil && errors.Is(err, ctx.Err()) {
					return
				}
				results <- result{index: task.index, err: err}
			}
		})
	}

	// Отправляем задания воркерам, назначая один слот на категорию. При отмене запроса прекращаем отправку.
	categorySlots := make(map[string]chan struct{})
sendJobs:
	for index, tx := range txs {
		slot := categorySlots[tx.Category]
		if slot == nil {
			slot = make(chan struct{}, 1)
			categorySlots[tx.Category] = slot
		}
		select {
		case <-ctx.Done():
			break sendJobs
		case jobs <- job{index: index, tx: tx, slot: slot}:
		}
	}
	close(jobs)
	wg.Wait()
	close(results)
	<-collected
	return summary, ctx.Err()
}

func (s *financeService) AddTransaction(ctx context.Context, ownerID int64, tx domain.Transaction) (domain.Transaction, error) {
	if err := tx.Validate(); err != nil {
		return domain.Transaction{}, err
	}

	budget, err := s.budgets.GetByCategory(ctx, ownerID, tx.Category)

	if errors.Is(err, domain.ErrBudgetNotFound) {
		// бюджета для категории нет — добавляем без проверки лимита
	} else if err != nil {
		return domain.Transaction{}, err
	} else {
		spent, err := s.expenses.SumByCategory(ctx, ownerID, tx.Category)
		if err != nil {
			return domain.Transaction{}, err
		}
		if spent+tx.Amount > budget.Limit {
			return domain.Transaction{}, domain.ErrBudgetExceeded
		}
	}

	id, err := s.expenses.Add(ctx, ownerID, tx)
	if err != nil {
		return domain.Transaction{}, err
	}
	s.invalidateReports(ctx, ownerID)
	tx.ID = id
	return tx, nil
}
