package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc"

	authv1 "auth/auth/v1"
	"auth/internal/api"
)

func main() {
	key := []byte(os.Getenv("JWT_SECRET"))
	if len(key) < 32 {
		log.Fatal("JWT_SECRET must be at least 32 bytes")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("open Auth database: invalid configuration")
	}
	defer db.Close()
	db.SetMaxOpenConns(10)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = db.PingContext(ctx)
	cancel()
	if err != nil {
		log.Fatal("Auth database is unavailable")
	}

	service, err := api.NewServer(db, key)
	if err != nil {
		log.Fatalf("initialize Auth: %v", err)
	}
	port := os.Getenv("AUTH_PORT")
	if port == "" {
		port = "50052"
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("listen for Auth gRPC: %v", err)
	}
	server := grpc.NewServer()
	authv1.RegisterAuthServiceServer(server, service)
	log.Printf("Auth listening on %s", listener.Addr())
	if err := server.Serve(listener); err != nil {
		log.Fatalf("serve Auth gRPC: %v", err)
	}
}
