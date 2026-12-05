package api

import (
	"encoding/csv"
	"log"
	"net/http"
	"strconv"
	"strings"

	ledgerv1 "gateway/ledger/v1"
)

func (h *Handler) exportTransactions(w http.ResponseWriter, r *http.Request) {
	response, err := h.ledger.ListTransactions(r.Context(), &ledgerv1.OwnerRequest{OwnerId: requestOwnerID(r)})
	if writeRPCError(w, r, err) {
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	writer := csv.NewWriter(w)
	if err := writer.Write([]string{"date", "category", "amount", "description"}); err != nil {
		log.Printf("write transactions CSV: %v", err)
		return
	}
	for _, tx := range response.GetTransactions() {
		if err := writer.Write([]string{
			tx.GetDate(), csvText(tx.GetCategory()),
			strconv.FormatFloat(tx.GetAmount(), 'f', 2, 64), csvText(tx.GetDescription()),
		}); err != nil {
			log.Printf("write transactions CSV: %v", err)
			return
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		log.Printf("flush transactions CSV: %v", err)
	}
}

func csvText(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}
