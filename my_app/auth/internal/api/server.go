package api

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"regexp"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authv1 "auth/auth/v1"
)

const tokenTTL = time.Hour

var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{3,32}$`)

type Server struct {
	authv1.UnimplementedAuthServiceServer
	db        *sql.DB
	key       []byte
	dummyHash []byte
}

func NewServer(db *sql.DB, key []byte) (*Server, error) {
	dummyHash, err := bcrypt.GenerateFromPassword([]byte("unused login password"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Server{db: db, key: key, dummyHash: dummyHash}, nil
}

func (s *Server) Register(ctx context.Context, req *authv1.Credentials) (*authv1.User, error) {
	username, password := req.GetUsername(), req.GetPassword()
	if !usernamePattern.MatchString(username) || len(password) < 12 || len(password) > 72 {
		return nil, status.Error(codes.InvalidArgument, "username must contain 3 to 32 lowercase letters, digits or underscores, and password must contain 12 to 72 bytes")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, authInternalError(ctx, err)
	}

	var id int64
	err = s.db.QueryRowContext(ctx,
		"INSERT INTO auth_users (username, password_hash) VALUES ($1, $2) RETURNING id",
		username, string(hash),
	).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "auth_users_username_key" {
		return nil, status.Error(codes.AlreadyExists, "username is already registered")
	}
	if err != nil {
		return nil, authInternalError(ctx, err)
	}
	return &authv1.User{Id: id, Username: username}, nil
}

func (s *Server) Login(ctx context.Context, req *authv1.Credentials) (*authv1.Token, error) {
	username, password := req.GetUsername(), req.GetPassword()
	if !usernamePattern.MatchString(username) || len(password) < 12 || len(password) > 72 {
		return nil, status.Error(codes.Unauthenticated, "invalid username or password")
	}

	var id int64
	var hash []byte
	err := s.db.QueryRowContext(ctx,
		"SELECT id, password_hash FROM auth_users WHERE username = $1", username,
	).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		hash = s.dummyHash
	} else if err != nil {
		return nil, authInternalError(ctx, err)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || id == 0 {
		return nil, status.Error(codes.Unauthenticated, "invalid username or password")
	}

	now := time.Now()
	claims := jwt.RegisteredClaims{
		Issuer:    "cashapp-auth",
		Subject:   strconv.FormatInt(id, 10),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(tokenTTL)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
	if err != nil {
		return nil, authInternalError(ctx, err)
	}
	return &authv1.Token{AccessToken: token, ExpiresIn: int64(tokenTTL / time.Second)}, nil
}

func authInternalError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	log.Printf("Auth operation failed: %v", err)
	return status.Error(codes.Internal, "authentication service error")
}
