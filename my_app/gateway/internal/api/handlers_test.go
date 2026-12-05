package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	ledgerv1 "gateway/ledger/v1"
)

const jsonCT = "application/json; charset=utf-8"
const testOwnerID int64 = 1

func newTestService(t *testing.T) ledgerv1.LedgerServiceClient {
	t.Helper()
	address := os.Getenv("LEDGER_TEST_ADDR")
	if address == "" {
		t.Skip("LEDGER_TEST_ADDR is required for tests against Ledger")
	}
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return ledgerv1.NewLedgerServiceClient(conn)
}

var testJWTKey = []byte("cashapp-gateway-test-signing-key-only")

func newTestMux(svc ledgerv1.LedgerServiceClient) http.Handler {
	return newTestMuxForOwner(svc, testOwnerID)
}

func newTestMuxForOwner(svc ledgerv1.LedgerServiceClient, ownerID int64) http.Handler {
	mux := http.NewServeMux()
	RegisterRoutes(mux, NewHandler(svc), testJWTKey)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer:    "cashapp-auth",
		Subject:   strconv.FormatInt(ownerID, 10),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(testJWTKey)
	if err != nil {
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
		mux.ServeHTTP(w, r)
	})
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func testCategory() string {
	return fmt.Sprintf("test-%d", time.Now().UnixNano())
}

func countByCategory(t *testing.T, svc ledgerv1.LedgerServiceClient, category string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()
	list, err := svc.ListTransactions(ctx, &ledgerv1.OwnerRequest{OwnerId: testOwnerID})
	require.NoError(t, err)
	n := 0
	for _, tx := range list.GetTransactions() {
		if tx.GetCategory() == category {
			n++
		}
	}
	return n
}

func TestCreateAndListBudgets(t *testing.T) {
	svc := newTestService(t)
	category := testCategory()
	mux := newTestMux(svc)

	// POST
	rec := do(t, mux, http.MethodPost, "/api/budgets", fmt.Sprintf(`{"category":%q,"limit":5000}`, category))
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

	var created BudgetResponse
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&created))
	assert.Equal(t, category, created.Category)
	assert.Equal(t, 5000.0, created.Limit)

	// GET (period в БД не хранится, сравниваем категорию и лимит)
	rec = do(t, mux, http.MethodGet, "/api/budgets", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

	var list []BudgetResponse
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&list))
	found := false
	for _, b := range list {
		if b.Category == category && b.Limit == 5000.0 {
			found = true
		}
	}
	assert.True(t, found, "budget %q not found in list", category)
}

func TestCreateBudgetBadRequest(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"invalid json", `{"category":`},
		{"zero limit", `{"category":"еда","limit":0}`},
		{"negative limit", `{"category":"еда","limit":-5}`},
		{"empty category", `{"category":"","limit":100}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var svc ledgerv1.LedgerServiceClient
			if json.Valid([]byte(tt.body)) {
				svc = newTestService(t)
			}
			rec := do(t, newTestMux(svc), http.MethodPost, "/api/budgets", tt.body)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

			var resp map[string]string
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
			assert.NotEmpty(t, resp["error"])
		})
	}
}

func TestTransactionsFlow(t *testing.T) {
	svc := newTestService(t)
	category := testCategory()
	mux := newTestMux(svc)

	rec := do(t, mux, http.MethodPost, "/api/budgets", fmt.Sprintf(`{"category":%q,"limit":5000}`, category))
	require.Equal(t, http.StatusCreated, rec.Code)

	t.Run("ok", func(t *testing.T) {
		rec := do(t, mux, http.MethodPost, "/api/transactions",
			fmt.Sprintf(`{"amount":3000,"category":%q,"description":"продукты","date":"2026-10-30"}`, category))
		assert.Equal(t, http.StatusCreated, rec.Code)
		assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

		var created TransactionResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&created))
		assert.Equal(t, 3000.0, created.Amount)
		assert.Equal(t, "2026-10-30", created.Date)

		rec = do(t, mux, http.MethodGet, "/api/transactions", "")
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

		var list []TransactionResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&list))
		assert.Contains(t, list, created)
	})

	t.Run("exceeded", func(t *testing.T) {
		// 3000 + 2500 > 5000
		rec := do(t, mux, http.MethodPost, "/api/transactions",
			fmt.Sprintf(`{"amount":2500,"category":%q,"date":"2026-10-30"}`, category))
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

		var resp map[string]string
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
		assert.Equal(t, "budget exceeded", resp["error"])
		assert.Equal(t, 1, countByCategory(t, svc, category))
	})

	t.Run("invalid_date", func(t *testing.T) {
		rec := do(t, mux, http.MethodPost, "/api/transactions",
			fmt.Sprintf(`{"amount":100,"category":%q,"date":"2026-02-30"}`, category))
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.JSONEq(t, `{"error":"transaction date must be a valid date in YYYY-MM-DD format"}`, rec.Body.String())
	})

	t.Run("bad_json", func(t *testing.T) {
		rec := do(t, mux, http.MethodPost, "/api/transactions", `{"amount":`)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

		var resp map[string]string
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
		assert.NotEmpty(t, resp["error"])
	})
}

func TestReportSummary(t *testing.T) {
	svc := newTestService(t)
	category := testCategory()
	mux := newTestMux(svc)

	const day = "2026-10-30"
	periods := []struct{ from, to string }{
		{day, day},
		{"2026-10-01", "2026-10-31"},
	}
	checkReports := func(want float64) {
		t.Helper()
		for _, period := range periods {
			path := "/api/reports/summary?from=" + period.from + "&to=" + period.to
			rec := do(t, mux, http.MethodGet, path, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))
			var report ReportSummaryResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&report))
			assert.Equal(t, period.from, report.StartDate)
			assert.Equal(t, period.to, report.EndDate)
			assert.Equal(t, want, report.Totals[category])
		}
	}

	rec := do(t, mux, http.MethodPost, "/api/transactions",
		fmt.Sprintf(`{"amount":700,"category":%q,"date":%q}`, category, day))
	require.Equal(t, http.StatusCreated, rec.Code)

	checkReports(700)

	rec = do(t, mux, http.MethodPost, "/api/transactions",
		fmt.Sprintf(`{"amount":50,"category":%q,"date":%q}`, category, day))
	require.Equal(t, http.StatusCreated, rec.Code)

	checkReports(750)

	rec = do(t, mux, http.MethodPost, "/api/transactions/bulk",
		fmt.Sprintf(`[{"amount":25,"category":%q,"date":%q},{"amount":-1,"category":%q,"date":%q}]`, category, day, category, day))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"amount must be greater than 0!"}]}`, rec.Body.String())
	checkReports(775)
}

func TestReportSummaryBadRequest(t *testing.T) {
	tests := []struct {
		name  string
		query string
	}{
		{"no params", ""},
		{"bad format", "?from=2026/10/01&to=2026-10-31"},
		{"from after to", "?from=2026-10-31&to=2026-10-01"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var svc ledgerv1.LedgerServiceClient
			if tt.query != "" {
				// Проверка дат выполняется на стороне Ledger.
				svc = newTestService(t)
			}

			rec := do(t, newTestMux(svc), http.MethodGet,
				"/api/reports/summary"+tt.query, "")

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))

			var resp map[string]string
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
			assert.NotEmpty(t, resp["error"])
		})
	}
}

type transactionRPCError struct {
	ledgerv1.LedgerServiceClient
	t    *testing.T
	code codes.Code
}

func (c transactionRPCError) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest, _ ...grpc.CallOption) (*ledgerv1.Transaction, error) {
	if _, ok := ctx.Deadline(); !ok {
		c.t.Error("Ledger request has no deadline")
	}
	if req.GetOwnerId() != testOwnerID {
		c.t.Error("Ledger request has an unexpected owner")
	}
	return nil, status.Error(c.code, "Ledger error")
}

func TestLedgerStatusMapping(t *testing.T) {
	for _, tt := range []struct {
		code codes.Code
		want int
	}{
		{codes.InvalidArgument, http.StatusBadRequest},
		{codes.FailedPrecondition, http.StatusConflict},
		{codes.Aborted, http.StatusConflict},
		{codes.DeadlineExceeded, http.StatusGatewayTimeout},
		{codes.Canceled, http.StatusGatewayTimeout},
		{codes.Internal, http.StatusInternalServerError},
	} {
		t.Run(tt.code.String(), func(t *testing.T) {
			mux := newTestMux(transactionRPCError{t: t, code: tt.code})
			rec := do(t, mux, http.MethodPost, "/api/transactions", `{"amount":100,"category":"food","date":"2026-01-15"}`)
			assert.Equal(t, tt.want, rec.Code)
			assert.Equal(t, jsonCT, rec.Header().Get("Content-Type"))
			if tt.want == http.StatusGatewayTimeout {
				assert.JSONEq(t, `{"error":"request canceled or timed out"}`, rec.Body.String())
			}
		})
	}
}

func TestBulkImport(t *testing.T) {
	mux := newTestMux(newTestService(t))
	category := testCategory()
	body := fmt.Sprintf(`[{"amount":60,"category":%q,"date":"2026-01-15"},{"amount":-1,"category":%q,"date":"2026-01-15"}]`, category, category)
	rec := do(t, mux, http.MethodPost, "/api/transactions/bulk", body)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"amount must be greater than 0!"}]}`, rec.Body.String())

	rec = do(t, mux, http.MethodPost, "/api/transactions/bulk", `[]`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"accepted":0,"rejected":0,"errors":[]}`, rec.Body.String())
}

func TestOwnersAreIsolated(t *testing.T) {
	client := newTestService(t)
	ownerID := time.Now().UnixNano()
	first := newTestMuxForOwner(client, ownerID)
	second := newTestMuxForOwner(client, ownerID+1)
	category := testCategory()

	rec := do(t, first, http.MethodPost, "/api/budgets", fmt.Sprintf(`{"category":%q,"limit":100}`, category))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = do(t, second, http.MethodPost, "/api/budgets", fmt.Sprintf(`{"category":%q,"limit":80}`, category))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	bulk := fmt.Sprintf(`[{"amount":60,"category":%q,"date":"2026-01-15","owner_id":%d}]`, category, ownerID+1)
	rec = do(t, first, http.MethodPost, "/api/transactions/bulk", bulk)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"accepted":1,"rejected":0,"errors":[]}`, rec.Body.String())
	const description = "обед, \"кофе\"\nна вынос"
	transaction := fmt.Sprintf(`{"amount":75,"category":%q,"date":"2026-01-15","description":%q}`, category, description)
	rec = do(t, second, http.MethodPost, "/api/transactions", transaction)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = do(t, first, http.MethodPost, "/api/transactions", transaction)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())

	for _, owner := range []struct {
		mux         http.Handler
		limit       float64
		amount      float64
		description string
	}{
		{first, 100, 60, ""},
		{second, 80, 75, description},
	} {
		for range 2 {
			rec = do(t, owner.mux, http.MethodGet, "/api/budgets", "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var budgets []BudgetResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&budgets))
			assert.Equal(t, []BudgetResponse{{Category: category, Limit: owner.limit}}, budgets)

			rec = do(t, owner.mux, http.MethodGet, "/api/reports/summary?from=2026-01-01&to=2026-01-31", "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var report ReportSummaryResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&report))
			assert.Equal(t, map[string]float64{category: owner.amount}, report.Totals)
			assert.Equal(t, owner.amount, report.TotalExpenses)
		}
		rec = do(t, owner.mux, http.MethodGet, "/api/transactions", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var transactions []TransactionResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&transactions))
		require.Len(t, transactions, 1)
		assert.Equal(t, category, transactions[0].Category)
		assert.Equal(t, owner.amount, transactions[0].Amount)

		rec = do(t, owner.mux, http.MethodGet, "/api/transactions/export.csv", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "text/csv; charset=utf-8", rec.Header().Get("Content-Type"))
		rows, err := csv.NewReader(rec.Body).ReadAll()
		require.NoError(t, err)
		assert.Equal(t, [][]string{
			{"date", "category", "amount", "description"},
			{"2026-01-15", category, fmt.Sprintf("%.2f", owner.amount), owner.description},
		}, rows)
	}

	rec = do(t, first, http.MethodPost, "/api/transactions",
		fmt.Sprintf(`{"amount":10,"category":%q,"date":"2026-01-15"}`, category))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	for _, owner := range []struct {
		mux    http.Handler
		amount float64
	}{
		{first, 70},
		{second, 75},
	} {
		rec = do(t, owner.mux, http.MethodGet, "/api/reports/summary?from=2026-01-01&to=2026-01-31", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var report ReportSummaryResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&report))
		assert.Equal(t, map[string]float64{category: owner.amount}, report.Totals)
	}

	rec = do(t, first, http.MethodPost, "/api/budgets", fmt.Sprintf(`{"category":%q,"limit":150}`, category))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	for _, owner := range []struct {
		mux     http.Handler
		limit   float64
		percent float64
	}{
		{first, 150, 46.67},
		{second, 80, 93.75},
	} {
		rec = do(t, owner.mux, http.MethodGet, "/api/budgets", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var budgets []BudgetResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&budgets))
		assert.Equal(t, []BudgetResponse{{Category: category, Limit: owner.limit}}, budgets)

		rec = do(t, owner.mux, http.MethodGet, "/api/reports/summary?from=2026-01-01&to=2026-01-31", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var report ReportSummaryResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&report))
		assert.Equal(t, CategoryBudget{BudgetLimit: &owner.limit, BudgetUsedPercent: &owner.percent}, report.Categories[category])
	}
}
