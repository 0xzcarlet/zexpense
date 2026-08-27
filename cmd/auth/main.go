package main

import (
	"context"
	"log"
	"net/http"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"zexpense/internal/database"
	"zexpense/internal/env"
	"zexpense/internal/id"
	"zexpense/internal/token"
	"zexpense/internal/web"
)

type server struct {
	db     *pgxpool.Pool
	secret string
}

func main() {
	ctx := context.Background()
	db, err := database.Open(ctx, env.Get("DATABASE_URL", "postgres://zexpense:zexpense@localhost:5432/authdb?sslmode=disable"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS users (
		id text PRIMARY KEY, email text NOT NULL UNIQUE, password_hash bytea NOT NULL,
		created_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		log.Fatal(err)
	}
	s := server{db: db, secret: env.Get("JWT_SECRET", "dev-only-change-this-secret-32chars")}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/register", s.register)
	mux.HandleFunc("POST /auth/login", s.login)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { web.JSON(w, 200, map[string]string{"status": "ok"}) })
	log.Println("auth listening on :8081")
	log.Fatal(web.Serve(":8081", mux))
}

func (s server) register(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := web.Decode(w, r, &input); err != nil {
		web.Error(w, 400, err.Error())
		return
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email {
		web.Error(w, 400, "invalid email")
		return
	}
	if len(input.Password) < 8 || len(input.Password) > 72 {
		web.Error(w, 400, "password must be 8-72 characters")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		web.Error(w, 500, "could not secure password")
		return
	}
	userID := id.New()
	if _, err = s.db.Exec(r.Context(), "INSERT INTO users (id, email, password_hash) VALUES ($1, $2, $3)", userID, input.Email, hash); err != nil {
		web.Error(w, 409, "email already registered")
		return
	}
	s.respondToken(w, userID, http.StatusCreated)
}

func (s server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := web.Decode(w, r, &input); err != nil {
		web.Error(w, 400, err.Error())
		return
	}
	var userID string
	var hash []byte
	err := s.db.QueryRow(r.Context(), "SELECT id, password_hash FROM users WHERE email=$1", strings.ToLower(strings.TrimSpace(input.Email))).Scan(&userID, &hash)
	if err != nil {
		if err != pgx.ErrNoRows {
			log.Printf("login query: %v", err)
		}
		web.Error(w, 401, "invalid credentials")
		return
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(input.Password)) != nil {
		web.Error(w, 401, "invalid credentials")
		return
	}
	s.respondToken(w, userID, http.StatusOK)
}

func (s server) respondToken(w http.ResponseWriter, userID string, status int) {
	raw, err := token.Issue(s.secret, userID)
	if err != nil {
		web.Error(w, 500, "could not issue token")
		return
	}
	web.JSON(w, status, map[string]string{"access_token": raw, "token_type": "Bearer"})
}
