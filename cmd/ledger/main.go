package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"zexpense/internal/database"
	"zexpense/internal/env"
	"zexpense/internal/events"
	"zexpense/internal/id"
	"zexpense/internal/money"
	"zexpense/internal/web"
)

type server struct {
	db *pgxpool.Pool
	js nats.JetStreamContext
}

func main() {
	ctx := context.Background()
	db, err := database.Open(ctx, env.Get("DATABASE_URL", "postgres://zexpense:zexpense@localhost:5432/ledgerdb?sslmode=disable"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS transactions (
		id text PRIMARY KEY, user_id text NOT NULL, occurred_at timestamptz NOT NULL,
		kind text NOT NULL CHECK (kind IN ('income','expense')), amount bigint NOT NULL CHECK (amount > 0),
		description text NOT NULL DEFAULT '', category_id text, source text NOT NULL CHECK (source IN ('manual','pdf')),
		fingerprint text, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(user_id, fingerprint))`); err != nil {
		log.Fatal(err)
	}
	if _, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS service_metadata (key text PRIMARY KEY);
		WITH first_run AS (INSERT INTO service_metadata (key) VALUES ('amount_minor_v1') ON CONFLICT DO NOTHING RETURNING 1)
		UPDATE transactions SET amount=amount*100 WHERE EXISTS (SELECT 1 FROM first_run)`); err != nil {
		log.Fatal(err)
	}
	nc, js, err := events.Connect(env.Get("NATS_URL", "nats://localhost:4222"))
	if err != nil {
		log.Fatal(err)
	}
	defer nc.Close()
	s := server{db: db, js: js}
	if _, err = js.QueueSubscribe("statement.parsed", "ledger", s.consumeStatement,
		nats.Durable("ledger-statements"), nats.ManualAck(), nats.DeliverAll()); err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /transactions", s.list)
	mux.HandleFunc("POST /transactions", s.create)
	mux.HandleFunc("PUT /transactions/{id}", s.update)
	mux.HandleFunc("DELETE /transactions/{id}", s.delete)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { web.JSON(w, 200, map[string]string{"status": "ok"}) })
	log.Println("ledger listening on :8082")
	log.Fatal(web.Serve(":8082", mux))
}

func (s server) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,user_id,occurred_at,kind,amount,description,COALESCE(category_id,''),source
		FROM transactions WHERE user_id=$1 ORDER BY occurred_at DESC, created_at DESC`, userID)
	if err != nil {
		web.Error(w, 500, "could not list transactions")
		return
	}
	defer rows.Close()
	items := []events.Transaction{}
	for rows.Next() {
		item, err := scanTransaction(rows)
		if err != nil {
			web.Error(w, 500, "could not read transactions")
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
	input, ok := transactionInput(w, r)
	if !ok {
		return
	}
	item := events.Transaction{ID: id.New(), UserID: userID, OccurredAt: input.occurredAt, Kind: input.kind, Amount: input.amount, Description: input.description, CategoryID: input.categoryID, Source: "manual"}
	err := s.db.QueryRow(r.Context(), `INSERT INTO transactions (id,user_id,occurred_at,kind,amount,description,category_id,source)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8)
		RETURNING id,user_id,occurred_at,kind,amount,description,COALESCE(category_id,''),source`,
		item.ID, item.UserID, item.OccurredAt, item.Kind, item.Amount, item.Description, item.CategoryID, item.Source).Scan(
		&item.ID, &item.UserID, &item.OccurredAt, &item.Kind, &item.Amount, &item.Description, &item.CategoryID, &item.Source)
	if err != nil {
		web.Error(w, 500, "could not create transaction")
		return
	}
	s.publish("created", item)
	web.JSON(w, 201, item)
}

func (s server) update(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	input, ok := transactionInput(w, r)
	if !ok {
		return
	}
	item := events.Transaction{ID: r.PathValue("id")}
	err := s.db.QueryRow(r.Context(), `UPDATE transactions SET occurred_at=$1,kind=$2,amount=$3,description=$4,category_id=NULLIF($5,'')
		WHERE id=$6 AND user_id=$7 RETURNING id,user_id,occurred_at,kind,amount,description,COALESCE(category_id,''),source`,
		input.occurredAt, input.kind, input.amount, input.description, input.categoryID, item.ID, userID).Scan(
		&item.ID, &item.UserID, &item.OccurredAt, &item.Kind, &item.Amount, &item.Description, &item.CategoryID, &item.Source)
	if err != nil {
		web.Error(w, 404, "transaction not found")
		return
	}
	s.publish("updated", item)
	web.JSON(w, 200, item)
}

func (s server) delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := web.UserID(r)
	if !ok {
		web.Error(w, 401, "user identity required")
		return
	}
	item, err := scanTransaction(s.db.QueryRow(r.Context(), `DELETE FROM transactions WHERE id=$1 AND user_id=$2
		RETURNING id,user_id,occurred_at,kind,amount,description,COALESCE(category_id,''),source`, r.PathValue("id"), userID))
	if err != nil {
		web.Error(w, 404, "transaction not found")
		return
	}
	s.publish("deleted", item)
	w.WriteHeader(http.StatusNoContent)
}

func (s server) consumeStatement(msg *nats.Msg) {
	var event events.StatementParsed
	if json.Unmarshal(msg.Data, &event) != nil {
		_ = msg.Term()
		return
	}
	for _, parsed := range event.Transactions {
		item := events.Transaction{ID: id.New(), UserID: event.UserID, OccurredAt: parsed.OccurredAt, Kind: parsed.Kind, Amount: parsed.Amount, Description: parsed.Description, Source: "pdf"}
		err := s.db.QueryRow(context.Background(), `INSERT INTO transactions (id,user_id,occurred_at,kind,amount,description,source,fingerprint)
			VALUES ($1,$2,$3,$4,$5,$6,'pdf',$7) ON CONFLICT (user_id,fingerprint) DO NOTHING
			RETURNING id,user_id,occurred_at,kind,amount,description,COALESCE(category_id,''),source`,
			item.ID, item.UserID, item.OccurredAt, item.Kind, item.Amount, item.Description, parsed.Fingerprint).Scan(
			&item.ID, &item.UserID, &item.OccurredAt, &item.Kind, &item.Amount, &item.Description, &item.CategoryID, &item.Source)
		if err == nil {
			s.publish("created", item)
		} else if err != pgx.ErrNoRows {
			log.Printf("commit statement %s: %v", event.ImportID, err)
			_ = msg.Nak()
			return
		}
	}
	if err := events.Publish(s.js, "statement.committed", events.StatementCommitted{ImportID: event.ImportID}); err != nil {
		log.Printf("publish committed statement %s: %v", event.ImportID, err)
		_ = msg.Nak()
		return
	}
	_ = msg.Ack()
}

func (s server) publish(action string, item events.Transaction) {
	if err := events.Publish(s.js, "transaction."+action, events.TransactionChanged{Action: action, Transaction: item}); err != nil {
		log.Printf("publish transaction event: %v", err)
	}
}

type transactionValues struct {
	occurredAt  time.Time
	kind        string
	amount      money.Amount
	description string
	categoryID  string
}

func transactionInput(w http.ResponseWriter, r *http.Request) (transactionValues, bool) {
	var input struct {
		Date        string       `json:"date"`
		Kind        string       `json:"kind"`
		Amount      money.Amount `json:"amount"`
		Description string       `json:"description"`
		CategoryID  string       `json:"category_id"`
	}
	if err := web.Decode(w, r, &input); err != nil {
		web.Error(w, 400, err.Error())
		return transactionValues{}, false
	}
	date, err := time.Parse("2006-01-02", input.Date)
	input.Description = strings.TrimSpace(input.Description)
	if err != nil || (input.Kind != "income" && input.Kind != "expense") || input.Amount <= 0 || len(input.Description) > 500 {
		web.Error(w, 400, "date, positive amount, and kind (income or expense) are required")
		return transactionValues{}, false
	}
	return transactionValues{date, input.Kind, input.Amount, input.Description, input.CategoryID}, true
}

type scanner interface{ Scan(...any) error }

func scanTransaction(row scanner) (events.Transaction, error) {
	var item events.Transaction
	err := row.Scan(&item.ID, &item.UserID, &item.OccurredAt, &item.Kind, &item.Amount, &item.Description, &item.CategoryID, &item.Source)
	return item, err
}
