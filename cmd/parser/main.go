package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/nats-io/nats.go"

	"zexpense/internal/bca"
	"zexpense/internal/env"
	"zexpense/internal/events"
)

func main() {
	nc, js, err := events.Connect(env.Get("NATS_URL", "nats://localhost:4222"))
	if err != nil {
		log.Fatal(err)
	}
	defer nc.Close()
	_, err = js.QueueSubscribe("statement.uploaded", "pdf-parser", func(msg *nats.Msg) {
		var event events.StatementUploaded
		if json.Unmarshal(msg.Data, &event) != nil {
			_ = msg.Term()
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		output, err := exec.CommandContext(ctx, "pdftotext", "-layout", event.Path, "-").CombinedOutput()
		if err == nil {
			var transactions []events.ParsedTransaction
			transactions, err = bca.Parse(string(output), event.UserID, time.Now())
			if err == nil {
				err = events.Publish(js, "statement.parsed", events.StatementParsed{ImportID: event.ImportID, UserID: event.UserID, Transactions: transactions})
			}
		}
		if err != nil {
			message := strings.TrimSpace(err.Error())
			if len(message) > 300 {
				message = message[:300]
			}
			if events.Publish(js, "statement.failed", events.StatementFailed{ImportID: event.ImportID, Error: message}) != nil {
				_ = msg.Nak()
				return
			}
			_ = msg.Ack()
			return
		}
		_ = os.Remove(event.Path)
		_ = msg.Ack()
	}, nats.Durable("bca-pdf-parser"), nats.ManualAck(), nats.DeliverAll())
	if err != nil {
		log.Fatal(err)
	}
	log.Println("parser worker running")
	select {}
}
