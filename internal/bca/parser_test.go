package bca

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	text := "PERIODE : AGUSTUS 2025\n01/08 SALDO AWAL 1,000.25\n01/08 TRANSFER DARI CUSTOMER 2,500,000.75 2,501,001.00\n02/08 GOPAY 75,000.00 DB 2,426,001.00"
	got, err := Parse(text, "user-1", time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Kind != "income" || got[0].Amount != 250000075 || got[0].OccurredAt.Year() != 2025 || got[1].Kind != "expense" {
		t.Fatalf("unexpected transactions: %#v", got)
	}
}
