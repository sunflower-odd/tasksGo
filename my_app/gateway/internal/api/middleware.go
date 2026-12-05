package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const defaultRequestTimeout = 2 * time.Second

type ownerContextKey struct{}

func requireJWT(key []byte, next http.Handler) http.Handler {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer("cashapp-auth"),
		jwt.WithExpirationRequired(),
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, rawToken, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if ok && strings.EqualFold(scheme, "Bearer") {
			claims := new(jwt.RegisteredClaims)
			_, err := parser.ParseWithClaims(rawToken, claims, func(_ *jwt.Token) (any, error) {
				return key, nil
			})
			if err == nil {
				ownerID, err := strconv.ParseInt(claims.Subject, 10, 64)
				if err == nil && ownerID > 0 {
					ctx := context.WithValue(r.Context(), ownerContextKey{}, ownerID)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}
		}

		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "missing or invalid access token")
	})
}

func requestOwnerID(r *http.Request) int64 {
	ownerID, _ := r.Context().Value(ownerContextKey{}).(int64)
	return ownerID
}

func AddTimeout(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), defaultRequestTimeout)
		defer cancel()

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
