package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	authv1 "gateway/auth/v1"
	"gateway/internal/api"
	ledgerv1 "gateway/ledger/v1"
)

func main() {
	key := []byte(os.Getenv("JWT_SECRET"))
	if len(key) < 32 {
		log.Fatal("JWT_SECRET must be at least 32 bytes")
	}

	authAddr := os.Getenv("AUTH_ADDR")
	if authAddr == "" {
		authAddr = "localhost:50052"
	}
	authConn, err := grpc.NewClient(authAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("create Auth client: %v", err)
	}

	ledgerAddr := os.Getenv("LEDGER_ADDR")
	if ledgerAddr == "" {
		ledgerAddr = "localhost:50051"
	}
	conn, err := grpc.NewClient(ledgerAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("create Ledger client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	health, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{}, grpc.WaitForReady(true))
	cancel()
	if err == nil && health.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		err = fmt.Errorf("health status is %s", health.GetStatus())
	}
	if err != nil {
		conn.Close()
		log.Fatalf("connect to Ledger at %s: %v", ledgerAddr, err)
	}
	log.Printf("Connected to Ledger at %s", ledgerAddr)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("pong"))
	})
	api.RegisterAuthRoutes(mux, authv1.NewAuthServiceClient(authConn))
	api.RegisterRoutes(mux, api.NewHandler(ledgerv1.NewLedgerServiceClient(conn)), key)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8083"
	}
	err = http.ListenAndServe(":"+port, api.Logger(mux))
	authConn.Close()
	conn.Close()
	log.Fatal(err)
}
