package ledgergrpc

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	ledgerv1 "ledger/ledger/v1"

	"ledger/internal/domain"
	"ledger/internal/service"
)

type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer
	service service.FinanceService
}

func NewServer(service service.FinanceService) *Server {
	return &Server{service: service}
}

func (s *Server) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	tx := transactionFromProto(req)
	if err := tx.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if _, err := time.Parse(time.DateOnly, tx.Date); err != nil {
		return nil, status.Error(codes.InvalidArgument, "transaction date must be a valid date in YYYY-MM-DD format")
	}
	created, err := s.service.AddTransaction(ctx, tx)
	if err != nil {
		return nil, rpcError(err)
	}
	return transactionToProto(created), nil
}

func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	txs, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ListTransactionsResponse{Transactions: make([]*ledgerv1.Transaction, 0, len(txs))}
	for _, tx := range txs {
		response.Transactions = append(response.Transactions, transactionToProto(tx))
	}
	return response, nil
}

func (s *Server) SetBudget(ctx context.Context, req *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
	budget := domain.Budget{Category: req.GetCategory(), Limit: req.GetLimit(), Period: req.GetPeriod()}
	if err := budget.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := s.service.SetBudget(ctx, budget); err != nil {
		return nil, rpcError(err)
	}
	return budgetToProto(budget), nil
}

func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	budgets, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ListBudgetsResponse{Budgets: make([]*ledgerv1.Budget, 0, len(budgets))}
	for _, budget := range budgets {
		response.Budgets = append(response.Budgets, budgetToProto(budget))
	}
	return response, nil
}

func (s *Server) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	report, err := s.service.GetReportSummary(ctx, req.GetFrom(), req.GetTo())
	if err != nil {
		return nil, rpcError(err)
	}
	return &ledgerv1.ReportSummaryResponse{From: report.StartDate, To: report.EndDate, Totals: report.Totals}, nil
}

func (s *Server) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	if req.GetWorkers() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "workers must be positive")
	}
	txs := make([]domain.Transaction, 0, len(req.GetTransactions()))
	for _, tx := range req.GetTransactions() {
		txs = append(txs, transactionFromProto(tx))
	}
	summary, err := s.service.ImportTransactions(ctx, txs, int(req.GetWorkers()))
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ImportTransactionsResponse{
		Accepted: int64(summary.Accepted),
		Rejected: int64(summary.Rejected),
		Errors:   make([]*ledgerv1.ImportError, 0, len(summary.Errors)),
	}
	for _, item := range summary.Errors {
		response.Errors = append(response.Errors, &ledgerv1.ImportError{Index: int64(item.Index), Error: item.Error})
	}
	return response, nil
}

func transactionFromProto(tx *ledgerv1.CreateTransactionRequest) domain.Transaction {
	return domain.Transaction{
		Amount: tx.GetAmount(), Category: tx.GetCategory(),
		Description: tx.GetDescription(), Date: tx.GetDate(),
	}
}

func transactionToProto(tx domain.Transaction) *ledgerv1.Transaction {
	return &ledgerv1.Transaction{
		Id: int64(tx.ID), Amount: tx.Amount, Category: tx.Category,
		Description: tx.Description, Date: tx.Date,
	}
}

func budgetToProto(budget domain.Budget) *ledgerv1.Budget {
	return &ledgerv1.Budget{Category: budget.Category, Limit: budget.Limit, Period: budget.Period}
}

func rpcError(err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, domain.ErrInvalidPeriod):
		return status.Error(codes.InvalidArgument, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}
