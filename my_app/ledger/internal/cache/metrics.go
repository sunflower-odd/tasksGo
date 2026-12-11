package cache

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
)

type cacheCounters struct {
	hits        atomic.Uint64
	misses      atomic.Uint64
	readErrors  atomic.Uint64
	writeErrors atomic.Uint64
}

// Metrics holds the cache counters for one Ledger instance.
type Metrics struct {
	report                   cacheCounters
	budget                   cacheCounters
	budgetInvalidationErrors atomic.Uint64
}

type cacheTotals struct {
	Hit         uint64 `json:"hit"`
	Miss        uint64 `json:"miss"`
	Error       uint64 `json:"error"`
	WriteErrors uint64 `json:"write_errors"`
}

func (c *cacheCounters) totals() cacheTotals {
	return cacheTotals{
		Hit:         c.hits.Load(),
		Miss:        c.misses.Load(),
		Error:       c.readErrors.Load(),
		WriteErrors: c.writeErrors.Load(),
	}
}

func (m *Metrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Report                   cacheTotals `json:"report"`
		Budget                   cacheTotals `json:"budget"`
		BudgetInvalidationErrors uint64      `json:"budget_invalidation_errors"`
	}{
		Report:                   m.report.totals(),
		Budget:                   m.budget.totals(),
		BudgetInvalidationErrors: m.budgetInvalidationErrors.Load(),
	})
}
