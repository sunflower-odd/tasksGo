package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestApplicationRoutesRequireToken(t *testing.T) {
	mux := http.NewServeMux()
	RegisterRoutes(mux, NewHandler(nil), testJWTKey)
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/transactions"},
		{http.MethodGet, "/api/transactions"},
		{http.MethodGet, "/api/transactions/export.csv"},
		{http.MethodPost, "/api/budgets"},
		{http.MethodGet, "/api/budgets"},
		{http.MethodGet, "/api/reports/summary"},
		{http.MethodPost, "/api/transactions/bulk"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			rec := do(t, mux, route.method, route.path, "")
			require.Equal(t, http.StatusUnauthorized, rec.Code)
		})
	}
}

func TestJWTValidation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		method     jwt.SigningMethod
		signingKey []byte
		issuer     string
		subject    string
		expiresAt  *jwt.NumericDate
		status     int
	}{
		{"valid", jwt.SigningMethodHS256, testJWTKey, "cashapp-auth", "42", jwt.NewNumericDate(time.Now().Add(time.Hour)), http.StatusNoContent},
		{"wrong signature", jwt.SigningMethodHS256, []byte("a different signing key"), "cashapp-auth", "42", jwt.NewNumericDate(time.Now().Add(time.Hour)), http.StatusUnauthorized},
		{"wrong algorithm", jwt.SigningMethodHS384, testJWTKey, "cashapp-auth", "42", jwt.NewNumericDate(time.Now().Add(time.Hour)), http.StatusUnauthorized},
		{"wrong issuer", jwt.SigningMethodHS256, testJWTKey, "another issuer", "42", jwt.NewNumericDate(time.Now().Add(time.Hour)), http.StatusUnauthorized},
		{"invalid owner", jwt.SigningMethodHS256, testJWTKey, "cashapp-auth", "0", jwt.NewNumericDate(time.Now().Add(time.Hour)), http.StatusUnauthorized},
		{"expired", jwt.SigningMethodHS256, testJWTKey, "cashapp-auth", "42", jwt.NewNumericDate(time.Now().Add(-time.Hour)), http.StatusUnauthorized},
		{"no expiration", jwt.SigningMethodHS256, testJWTKey, "cashapp-auth", "42", nil, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token, err := jwt.NewWithClaims(tc.method, jwt.RegisteredClaims{
				Issuer: tc.issuer, Subject: tc.subject, ExpiresAt: tc.expiresAt,
			}).SignedString(tc.signingKey)
			require.NoError(t, err)

			handler := requireJWT(testJWTKey, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, int64(42), requestOwnerID(r))
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodGet, "/api/transactions?owner_id=99", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code)
		})
	}
}
