package api

import (
	"net/http"
)

func RegisterRoutes(mux *http.ServeMux, h *Handler, key []byte) {
	protected := func(handler http.HandlerFunc) http.Handler {
		return requireJWT(key, AddTimeout(handler))
	}
	mux.Handle("POST /api/transactions", protected(h.createTransaction))
	mux.Handle("GET /api/transactions", protected(h.getTransactions))
	mux.Handle("GET /api/transactions/export.csv", protected(h.exportTransactions))
	mux.Handle("POST /api/budgets", protected(h.createBudget))
	mux.Handle("GET /api/budgets", protected(h.getBudgets))
	mux.Handle("GET /api/reports/summary", protected(h.getReportSummary))
	mux.Handle("POST /api/transactions/bulk", protected(h.createTransactionsBulk))
}
