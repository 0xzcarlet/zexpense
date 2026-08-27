package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"zexpense/internal/database"
	"zexpense/internal/env"
	"zexpense/internal/events"
	"zexpense/internal/id"
	"zexpense/internal/web"
)

const maxPDFSize = 20 << 20

type statementImport struct {
	ID        string    `json:"id"`
	Filename  string    `json:"filename"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type server struct {
	db      *pgxpool.Pool
	js      nats.JetStreamContext
	storage string
}

func main() {
	ctx := context.Background()
	db, err := database.Open(ctx, env.Get("DATABASE_URL", "postgres://zexpense:zexpense@localhost:5432/importdb?sslmode=disable"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS statement_imports (
		id text PRIMARY KEY, user_id text NOT NULL, filename text NOT NULL, status text NOT NULL,
		error text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		log.Fatal(err)
	}
	nc, js, err := events.Connect(env.Get("NATS_URL", "nats://localhost:4222"))
	if err != nil {
		log.Fatal(err)
	}
	defer nc.Close()
	s := server{db: db, js: js, storage: env.Get("IMPORT_DIR", "./data/imports")}
	if err = os.MkdirAll(s.storage, 0700); err != nil {
		log.Fatal(err)
	}
	if _, err = js.QueueSubscribe("statement.committed", "import-status", s.consumeStatus,
		nats.Durable("import-committed"), nats.ManualAck(), nats.DeliverAll()); err != nil {
		log.Fatal(err)
	}
	if _, err = js.QueueSubscribe("statement.failed", "import-status-failed", s.consumeStatus,
		nats.Durable("import-failed"), nats.ManualAck(), nats.DeliverAll()); err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /imports", s.list)
	mux.HandleFunc("POST /imports", s.upload)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { web.JSON(w, 200, map[string]string{"status": "ok"}) })
	log.Println("importer listening on :8084")
	log.Fatal(web.Serve(":8084", mux))
}

func (s server) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,filename,status,error,created_at FROM statement_imports
		WHERE user_id=$1 ORDER BY created_at DESC`, userID)
	if err != nil {
		web.Error(w, 500, "could not list imports")
		return
	}
	defer rows.Close()
	items := []statementImport{}
	for rows.Next() {
		var item statementImport
		if err := rows.Scan(&item.ID, &item.Filename, &item.Status, &item.Error, &item.CreatedAt); err != nil {
			web.Error(w, 500, "could not read imports")
			return
		}
		items = append(items, item)
	}
	web.JSON(w, 200, items)
}

func (s server) upload(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPDFSize+1<<20)
	file, header, err := r.FormFile("statement")
	if err != nil {
		web.Error(w, 400, "multipart field 'statement' is required")
		return
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(header.Filename), ".pdf") {
		web.Error(w, 400, "only PDF statements are accepted")
		return
	}
	magic := make([]byte, 5)
	if _, err = io.ReadFull(file, magic); err != nil || string(magic) != "%PDF-" {
		web.Error(w, 400, "file is not a valid PDF")
		return
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		web.Error(w, 400, "could not read PDF")
		return
	}
	importID := id.New()
	dir := filepath.Join(s.storage, userID)
	if err = os.MkdirAll(dir, 0700); err != nil {
		web.Error(w, 500, "could not prepare storage")
		return
	}
	path := filepath.Join(dir, importID+".pdf")
	destination, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		web.Error(w, 500, "could not store PDF")
		return
	}
	written, copyErr := io.Copy(destination, io.LimitReader(file, maxPDFSize+1))
	closeErr := destination.Close()
	if copyErr != nil || closeErr != nil || written > maxPDFSize {
		_ = os.Remove(path)
		web.Error(w, 400, "PDF exceeds 20 MB or could not be stored")
		return
	}
	item := statementImport{ID: importID, Filename: filepath.Base(header.Filename), Status: "queued"}
	err = s.db.QueryRow(r.Context(), `INSERT INTO statement_imports (id,user_id,filename,status) VALUES ($1,$2,$3,$4) RETURNING created_at`,
		item.ID, userID, item.Filename, item.Status).Scan(&item.CreatedAt)
	if err == nil {
		err = events.Publish(s.js, "statement.uploaded", events.StatementUploaded{ImportID: importID, UserID: userID, Path: path})
	}
	if err != nil {
		_ = os.Remove(path)
		_, _ = s.db.Exec(r.Context(), "UPDATE statement_imports SET status='failed',error=$1 WHERE id=$2", "could not queue import", importID)
		web.Error(w, 503, "could not queue import")
		return
	}
	web.JSON(w, 202, item)
}

func (s server) consumeStatus(msg *nats.Msg) {
	var envelope struct {
		ImportID string `json:"import_id"`
		Error    string `json:"error"`
	}
	if json.Unmarshal(msg.Data, &envelope) != nil || envelope.ImportID == "" {
		_ = msg.Term()
		return
	}
	status := "completed"
	if msg.Subject == "statement.failed" {
		status = "failed"
	}
	if _, err := s.db.Exec(context.Background(), "UPDATE statement_imports SET status=$1,error=$2 WHERE id=$3", status, envelope.Error, envelope.ImportID); err != nil {
		_ = msg.Nak()
		return
	}
	_ = msg.Ack()
}
