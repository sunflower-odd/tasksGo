package api

import (
	"encoding/json"
	"io"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authv1 "gateway/auth/v1"
)

func RegisterAuthRoutes(mux *http.ServeMux, client authv1.AuthServiceClient) {
	mux.Handle("POST /api/auth/register", AddTimeout(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := readCredentials(w, r)
		if req == nil {
			return
		}
		user, err := client.Register(r.Context(), req)
		if writeAuthError(w, r, err) {
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": user.GetId(), "username": user.GetUsername()})
	})))
	mux.Handle("POST /api/auth/login", AddTimeout(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := readCredentials(w, r)
		if req == nil {
			return
		}
		token, err := client.Login(r.Context(), req)
		if writeAuthError(w, r, err) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": token.GetAccessToken(),
			"token_type":   "Bearer",
			"expires_in":   token.GetExpiresIn(),
		})
	})))
}

func readCredentials(w http.ResponseWriter, r *http.Request) *authv1.Credentials {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	var credentials *struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	var extra json.RawMessage
	if err := decoder.Decode(&credentials); err != nil || credentials == nil || decoder.Decode(&extra) != io.EOF {
		writeError(w, http.StatusBadRequest, "expected a JSON object with username and password")
		return nil
	}
	return &authv1.Credentials{Username: credentials.Username, Password: credentials.Password}
}

func writeAuthError(w http.ResponseWriter, r *http.Request, err error) bool {
	if r.Context().Err() != nil || err == nil {
		return writeRPCError(w, r, err)
	}
	rpcStatus := status.Convert(err)
	switch rpcStatus.Code() {
	case codes.AlreadyExists:
		writeError(w, http.StatusConflict, rpcStatus.Message())
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, rpcStatus.Message())
	case codes.Unavailable:
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
	default:
		return writeRPCError(w, r, err)
	}
	return true
}
