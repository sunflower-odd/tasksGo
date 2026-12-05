package api

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ledgerv1 "gateway/ledger/v1"
)

func writeJSON(w http.ResponseWriter, statusCode int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, statusCode int, msg string) {
	writeJSON(w, statusCode, map[string]string{"error": msg})
}

func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

func writeRPCError(w http.ResponseWriter, r *http.Request, err error) bool {
	if r.Context().Err() != nil {
		writeError(w, http.StatusGatewayTimeout, "request canceled or timed out")
		return true
	}
	if err == nil {
		return false
	}

	rpcStatus := status.Convert(err)
	switch rpcStatus.Code() {
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, rpcStatus.Message())
	case codes.FailedPrecondition, codes.Aborted:
		writeError(w, http.StatusConflict, rpcStatus.Message())
	case codes.DeadlineExceeded, codes.Canceled:
		writeError(w, http.StatusGatewayTimeout, "request canceled or timed out")
	default:
		writeError(w, http.StatusInternalServerError, rpcStatus.Message())
	}
	return true
}

type Handler struct {
	ledger ledgerv1.LedgerServiceClient
}

func NewHandler(client ledgerv1.LedgerServiceClient) *Handler {
	return &Handler{ledger: client}
}

func (h *Handler) createTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.ledger.AddTransaction(r.Context(), &ledgerv1.CreateTransactionRequest{
		OwnerId: requestOwnerID(r), Transaction: req.toProto(),
	})
	if writeRPCError(w, r, err) {
		return
	}
	writeJSON(w, http.StatusCreated, transactionFromProto(created))
}

func (h *Handler) createBudget(w http.ResponseWriter, r *http.Request) {
	var req CreateBudgetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	budget := req.toProto()
	budget.OwnerId = requestOwnerID(r)
	created, err := h.ledger.SetBudget(r.Context(), budget)
	if writeRPCError(w, r, err) {
		return
	}
	writeJSON(w, http.StatusCreated, budgetFromProto(created))
}

func (h *Handler) getTransactions(w http.ResponseWriter, r *http.Request) {
	response, err := h.ledger.ListTransactions(r.Context(), &ledgerv1.OwnerRequest{OwnerId: requestOwnerID(r)})
	if writeRPCError(w, r, err) {
		return
	}

	txs := make([]TransactionResponse, 0, len(response.GetTransactions()))
	for _, tx := range response.GetTransactions() {
		txs = append(txs, transactionFromProto(tx))
	}
	writeJSON(w, http.StatusOK, txs)
}

func (h *Handler) getBudgets(w http.ResponseWriter, r *http.Request) {
	response, err := h.ledger.ListBudgets(r.Context(), &ledgerv1.OwnerRequest{OwnerId: requestOwnerID(r)})
	if writeRPCError(w, r, err) {
		return
	}

	budgets := make([]BudgetResponse, 0, len(response.GetBudgets()))
	for _, budget := range response.GetBudgets() {
		budgets = append(budgets, budgetFromProto(budget))
	}
	writeJSON(w, http.StatusOK, budgets)
}

func (h *Handler) getReportSummary(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" || to == "" {
		writeError(w, http.StatusBadRequest, "query parameters from and to are required (YYYY-MM-DD)")
		return
	}

	report, err := h.ledger.GetReportSummary(r.Context(), &ledgerv1.ReportSummaryRequest{
		OwnerId: requestOwnerID(r), From: from, To: to,
	})
	if writeRPCError(w, r, err) {
		return
	}
	totals := report.GetTotals()
	if totals == nil {
		totals = map[string]float64{}
	}
	categories := make(map[string]CategoryBudget, len(report.GetCategories()))
	for category, budget := range report.GetCategories() {
		categories[category] = CategoryBudget{
			BudgetLimit: budget.BudgetLimit, BudgetUsedPercent: budget.BudgetUsedPercent,
		}
	}
	writeJSON(w, http.StatusOK, ReportSummaryResponse{
		StartDate: report.GetFrom(), EndDate: report.GetTo(), Totals: totals,
		TotalExpenses: report.GetTotalExpenses(), Categories: categories,
	})
}

func (h *Handler) createTransactionsBulk(w http.ResponseWriter, r *http.Request) {
	const defaultWorkers = 4
	var req []CreateTransactionRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req == nil {
		writeError(w, http.StatusBadRequest, "expected a JSON array of transactions")
		return
	}

	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must contain exactly one JSON array")
		return
	}

	batch := &ledgerv1.ImportTransactionsRequest{
		OwnerId:      requestOwnerID(r),
		Transactions: make([]*ledgerv1.TransactionInput, 0, len(req)),
		Workers:      defaultWorkers,
	}
	for _, tx := range req {
		batch.Transactions = append(batch.Transactions, tx.toProto())
	}

	result, err := h.ledger.ImportTransactions(r.Context(), batch)
	if writeRPCError(w, r, err) {
		return
	}
	summary := ImportSummaryResponse{
		Accepted: result.GetAccepted(), Rejected: result.GetRejected(),
		Errors: make([]ImportErrorResponse, 0, len(result.GetErrors())),
	}
	for _, item := range result.GetErrors() {
		summary.Errors = append(summary.Errors, ImportErrorResponse{Index: item.GetIndex(), Error: item.GetError()})
	}
	writeJSON(w, http.StatusOK, summary)
}
