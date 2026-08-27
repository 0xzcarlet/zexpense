package bca

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"zexpense/internal/events"
	"zexpense/internal/money"
)

var (
	transactionLine = regexp.MustCompile(`(?m)^\s*(\d{2}/\d{2})\s+(.+?)\s+([\d,]+\.\d{2})(?:\s+(DB))?(?:\s+[\d,]+\.\d{2})?\s*$`)
	yearPattern     = regexp.MustCompile(`\b20\d{2}\b`)
)

func Parse(text, userID string, now time.Time) ([]events.ParsedTransaction, error) {
	year := statementYear(text, now.Year())
	matches := transactionLine.FindAllStringSubmatch(text, -1)
	transactions := make([]events.ParsedTransaction, 0, len(matches))
	for _, match := range matches {
		description := strings.Join(strings.Fields(match[2]), " ")
		if strings.EqualFold(description, "SALDO AWAL") {
			continue
		}
		occurredAt, err := time.ParseInLocation("02/01/2006", match[1]+"/"+strconv.Itoa(year), now.Location())
		if err != nil {
			continue
		}
		amount, err := rupiah(match[3])
		if err != nil || amount <= 0 {
			continue
		}
		kind := "expense"
		if match[4] == "" {
			kind = "income"
		}
		fingerprint := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%d|%s", userID, occurredAt.Format("2006-01-02"), kind, amount, description)))
		transactions = append(transactions, events.ParsedTransaction{
			OccurredAt: occurredAt, Kind: kind, Amount: amount, Description: description,
			Fingerprint: hex.EncodeToString(fingerprint[:]),
		})
	}
	if len(transactions) == 0 {
		return nil, fmt.Errorf("no BCA transaction rows recognized")
	}
	return transactions, nil
}

func statementYear(text string, fallback int) int {
	lines := strings.SplitN(text, "\n", 16)
	for _, line := range lines {
		if value := yearPattern.FindString(line); value != "" {
			year, _ := strconv.Atoi(value)
			return year
		}
	}
	return fallback
}

func rupiah(value string) (money.Amount, error) {
	value = strings.ReplaceAll(value, ",", "")
	return money.Parse(value)
}
