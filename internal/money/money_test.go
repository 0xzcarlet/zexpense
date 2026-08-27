package money

import (
	"encoding/json"
	"testing"
)

func TestAmountJSON(t *testing.T) {
	var amount Amount
	if err := json.Unmarshal([]byte(`"1234.56"`), &amount); err != nil || amount != 123456 {
		t.Fatalf("parse: amount=%d err=%v", amount, err)
	}
	got, err := json.Marshal(amount)
	if err != nil || string(got) != `"1234.56"` {
		t.Fatalf("marshal: %s err=%v", got, err)
	}
}
