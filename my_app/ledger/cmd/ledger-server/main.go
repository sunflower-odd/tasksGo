package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"ledger"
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

	svc, closeService, err := ledger.NewService(ctx)
	if err != nil {
		listener.Close()
		log.Fatalf("initialize Ledger: %v", err)
	}
	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServiceServer(server, ledgergrpc.NewServer(svc))
	healthpb.RegisterHealthServer(server, health.NewServer())
	go func() {
		<-ctx.Done()
		server.Stop()
	}()

	log.Printf("Ledger gRPC listening on %s", listener.Addr())
	serveErr := server.Serve(listener)
	if errors.Is(serveErr, grpc.ErrServerStopped) {
		serveErr = nil
	}
	if err := errors.Join(serveErr, closeService()); err != nil {
		log.Fatal(err)
	}
}
