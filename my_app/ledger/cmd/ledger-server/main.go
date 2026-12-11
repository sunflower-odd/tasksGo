package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"ledger/internal/app"
	"ledger/internal/cache"
	ledgergrpc "ledger/internal/transport/grpc"
	ledgerv1 "ledger/ledger/v1"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	port := os.Getenv("LEDGER_PORT")
	if port == "" {
		port = "50051"
	}
	address := "0.0.0.0:" + port
	listener, err := net.Listen("tcp", address)
	if err != nil {
		log.Fatalf("listen for Ledger gRPC: %v", err)
	}

	metricsPort := os.Getenv("LEDGER_METRICS_PORT")
	if metricsPort == "" {
		metricsPort = "9091"
	}
	metricsListener, err := net.Listen("tcp", ":"+metricsPort)
	if err != nil {
		listener.Close()
		log.Fatalf("listen for Ledger metrics: %v", err)
	}

	metrics := &cache.Metrics{}
	svc, closeService, err := app.NewWithCacheMetrics(ctx, metrics)
	if err != nil {
		listener.Close()
		metricsListener.Close()
		log.Fatalf("initialize Ledger: %v", err)
	}
	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServiceServer(server, ledgergrpc.NewServer(svc))
	healthpb.RegisterHealthServer(server, health.NewServer())
	go func() {
		<-ctx.Done()
		server.Stop()
	}()

	metricsMux := http.NewServeMux()
	metricsMux.Handle("GET /metrics", metrics)
	metricsServer := &http.Server{
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      5 * time.Second,
	}
	metricsDone := make(chan error, 1)
	go func() {
		err := metricsServer.Serve(metricsListener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		metricsDone <- err
		cancel()
	}()

	log.Printf("Ledger metrics listening on %s/metrics", metricsListener.Addr())
	log.Printf("Ledger gRPC listening on %s", listener.Addr())
	serveErr := server.Serve(listener)
	if errors.Is(serveErr, grpc.ErrServerStopped) {
		serveErr = nil
	}
	if err := errors.Join(serveErr, metricsServer.Close(), <-metricsDone, closeService()); err != nil {
		log.Fatal(err)
	}
}
