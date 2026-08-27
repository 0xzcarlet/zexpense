package events

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/nats-io/nats.go"

	"zexpense/internal/money"
)

type ParsedTransaction struct {
	OccurredAt  time.Time    `json:"occurred_at"`
	Kind        string       `json:"kind"`
	Amount      money.Amount `json:"amount"`
	Description string       `json:"description"`
	Fingerprint string       `json:"fingerprint"`
}

type StatementUploaded struct {
	ImportID string `json:"import_id"`
	UserID   string `json:"user_id"`
	Path     string `json:"path"`
}

type StatementParsed struct {
	ImportID     string              `json:"import_id"`
	UserID       string              `json:"user_id"`
	Transactions []ParsedTransaction `json:"transactions"`
}

type StatementFailed struct {
	ImportID string `json:"import_id"`
	Error    string `json:"error"`
}

type StatementCommitted struct {
	ImportID string `json:"import_id"`
}

type Transaction struct {
	ID          string       `json:"id"`
	UserID      string       `json:"user_id"`
	OccurredAt  time.Time    `json:"occurred_at"`
	Kind        string       `json:"kind"`
	Amount      money.Amount `json:"amount"`
	Description string       `json:"description"`
	CategoryID  string       `json:"category_id,omitempty"`
	Source      string       `json:"source"`
}

type TransactionChanged struct {
	Action      string      `json:"action"`
	Transaction Transaction `json:"transaction"`
}

func Connect(url string) (*nats.Conn, nats.JetStreamContext, error) {
	nc, err := nats.Connect(url)
	if err != nil {
		return nil, nil, err
	}
	js, err := nc.JetStream()
	if err != nil {
		nc.Close()
		return nil, nil, err
	}
	_, err = js.AddStream(&nats.StreamConfig{
		Name:     "ZEXPENSE",
		Subjects: []string{"statement.*", "transaction.*"},
		Storage:  nats.FileStorage,
	})
	if err != nil && !errors.Is(err, nats.ErrStreamNameAlreadyInUse) {
		var apiErr *nats.APIError
		if !errors.As(err, &apiErr) || apiErr.ErrorCode != 10058 {
			nc.Close()
			return nil, nil, err
		}
	}
	return nc, js, nil
}

func Publish(js nats.JetStreamContext, subject string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = js.Publish(subject, b)
	return err
}
