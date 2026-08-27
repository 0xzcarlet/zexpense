package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"zexpense/internal/database"
	"zexpense/internal/env"
	"zexpense/internal/events"
	"zexpense/internal/money"
	"zexpense/internal/web"
)

type server struct{ db *pgxpool.Pool }

func main() {
	ctx := context.Background()
	db, err := database.Open(ctx, env.Get("DATABASE_URL", "postgres://zexpense:zexpense@localhost:5432/reportdb?sslmode=disable"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS transaction_projection (
		id text PRIMARY KEY, user_id text NOT NULL, occurred_at timestamptz NOT NULL,
		kind text NOT NULL, amount bigint NOT NULL, category_id text NOT NULL DEFAULT '')`); err != nil {
		log.Fatal(err)
	}
	if _, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS service_metadata (key text PRIMARY KEY);
		WITH first_run AS (INSERT INTO service_metadata (key) VALUES ('amount_minor_v1') ON CONFLICT DO NOTHING RETURNING 1)
		UPDATE transaction_projection SET amount=amount*100 WHERE EXISTS (SELECT 1 FROM first_run)`); err != nil {
		log.Fatal(err)
	}
	nc, js, err := events.Connect(env.Get("NATS_URL", "nats://localhost:4222"))
	if err != nil {
		log.Fatal(err)
	}
	defer nc.Close()
	s := server{db: db}
	if _, err = js.QueueSubscribe("transaction.*", "report", s.consume,
		nats.Durable("report-projection"), nats.ManualAck(), nats.DeliverAll()); err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /reports/monthly", s.monthly)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { web.JSON(w, 200, map[string]string{"status": "ok"}) })
	log.Println("report listening on :8085")
	log.Fatal(web.Serve(":8085", mux))
}

func (s server) consume(msg *nats.Msg) {
	var event events.TransactionChanged
	if json.Unmarshal(msg.Data, &event) != nil {
		_ = msg.Term()
		return
	}
	var err error
	if event.Action == "deleted" {
		_, err = s.db.Exec(context.Background(), "DELETE FROM transaction_projection WHERE id=$1", event.Transaction.ID)
	} else {
		_, err = s.db.Exec(context.Background(), `INSERT INTO transaction_projection (id,user_id,occurred_at,kind,amount,category_id)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (id) DO UPDATE SET occurred_at=EXCLUDED.occurred_at,
			kind=EXCLUDED.kind,amount=EXCLUDED.amount,category_id=EXCLUDED.category_id`,
			event.Transaction.ID, event.Transaction.UserID, event.Transaction.OccurredAt, event.Transaction.Kind, event.Transaction.Amount, event.Transaction.CategoryID)
	}
	if err != nil {
		_ = msg.Nak()
		return
	}
	_ = msg.Ack()
}

func (s server) monthly(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	month := r.URL.Query().Get("month")
	if month == "" {
		month = time.Now().Format("2006-01")
	}
	start, err := time.Parse("2006-01", month)
	if err != nil {
		web.Error(w, 400, "month must use YYYY-MM format")
		return
	}
	end := start.AddDate(0, 1, 0)
	var income, expense money.Amount
	err = s.db.QueryRow(r.Context(), `SELECT COALESCE(SUM(amount) FILTER (WHERE kind='income'),0),
		COALESCE(SUM(amount) FILTER (WHERE kind='expense'),0) FROM transaction_projection
		WHERE user_id=$1 AND occurred_at >= $2 AND occurred_at < $3`, userID, start, end).Scan(&income, &expense)
	if err != nil {
		web.Error(w, 500, "could not build report")
		return
	}
	web.JSON(w, 200, map[string]any{"month": month, "income": income, "expense": expense, "balance": income - expense})
}
