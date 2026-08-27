package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"zexpense/internal/database"
	"zexpense/internal/env"
	"zexpense/internal/id"
	"zexpense/internal/web"
)

type category struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"created_at"`
}

type server struct{ db *pgxpool.Pool }

func main() {
	ctx := context.Background()
	db, err := database.Open(ctx, env.Get("DATABASE_URL", "postgres://zexpense:zexpense@localhost:5432/categorydb?sslmode=disable"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS categories (
		id text PRIMARY KEY, user_id text NOT NULL, name text NOT NULL, kind text NOT NULL CHECK (kind IN ('income','expense')),
		created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(user_id, name, kind))`); err != nil {
		log.Fatal(err)
	}
	s := server{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /categories", s.list)
	mux.HandleFunc("POST /categories", s.create)
	mux.HandleFunc("PUT /categories/{id}", s.update)
	mux.HandleFunc("DELETE /categories/{id}", s.delete)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { web.JSON(w, 200, map[string]string{"status": "ok"}) })
	log.Println("category listening on :8083")
	log.Fatal(web.Serve(":8083", mux))
}

func (s server) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	s.seed(r.Context(), userID)
	rows, err := s.db.Query(r.Context(), "SELECT id, name, kind, created_at FROM categories WHERE user_id=$1 ORDER BY kind, name", userID)
	if err != nil {
		web.Error(w, 500, "could not list categories")
		return
	}
	defer rows.Close()
	items := []category{}
	for rows.Next() {
		var item category
		if err := rows.Scan(&item.ID, &item.Name, &item.Kind, &item.CreatedAt); err != nil {
			web.Error(w, 500, "could not read categories")
			return
		}
		items = append(items, item)
	}
	web.JSON(w, 200, items)
}

func (s server) create(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	name, kind, ok := categoryInput(w, r)
	if !ok {
		return
	}
	item := category{ID: id.New(), Name: name, Kind: kind}
	err := s.db.QueryRow(r.Context(), `INSERT INTO categories (id,user_id,name,kind) VALUES ($1,$2,$3,$4)
		RETURNING created_at`, item.ID, userID, item.Name, item.Kind).Scan(&item.CreatedAt)
	if err != nil {
		web.Error(w, 409, "category already exists")
		return
	}
	web.JSON(w, 201, item)
}

func (s server) update(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	name, kind, ok := categoryInput(w, r)
	if !ok {
		return
	}
	item := category{ID: r.PathValue("id"), Name: name, Kind: kind}
	err := s.db.QueryRow(r.Context(), `UPDATE categories SET name=$1,kind=$2 WHERE id=$3 AND user_id=$4
		RETURNING created_at`, name, kind, item.ID, userID).Scan(&item.CreatedAt)
	if err != nil {
		web.Error(w, 404, "category not found or name already used")
		return
	}
	web.JSON(w, 200, item)
}

func (s server) delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	result, err := s.db.Exec(r.Context(), "DELETE FROM categories WHERE id=$1 AND user_id=$2", r.PathValue("id"), userID)
	if err != nil || result.RowsAffected() == 0 {
		web.Error(w, 404, "category not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) seed(ctx context.Context, userID string) {
	defaults := [][2]string{{"Salary", "income"}, {"Other Income", "income"}, {"Food", "expense"}, {"Transport", "expense"}, {"Bills", "expense"}, {"Shopping", "expense"}}
	for _, item := range defaults {
		_, _ = s.db.Exec(ctx, "INSERT INTO categories (id,user_id,name,kind) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING", id.New(), userID, item[0], item[1])
	}
}

func categoryInput(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	var input struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := web.Decode(w, r, &input); err != nil {
		web.Error(w, 400, err.Error())
		return "", "", false
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 60 || (input.Kind != "income" && input.Kind != "expense") {
		web.Error(w, 400, "name and kind (income or expense) are required")
		return "", "", false
	}
	return input.Name, input.Kind, true
}
