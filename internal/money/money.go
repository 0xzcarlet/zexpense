package money

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Amount stores one hundredth of a rupiah so bank-statement fractions stay exact.
type Amount int64

func Parse(value string) (Amount, error) {
	value = strings.TrimSpace(value)
	negative := strings.HasPrefix(value, "-")
	value = strings.TrimPrefix(value, "-")
	whole, fraction, found := strings.Cut(value, ".")
	if !found {
		fraction = "00"
	}
	if whole == "" || len(fraction) > 2 {
		return 0, fmt.Errorf("invalid money amount")
	}
	fraction += strings.Repeat("0", 2-len(fraction))
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > (math.MaxInt64-99)/100 {
		return 0, fmt.Errorf("invalid money amount")
	}
	f, err := strconv.ParseInt(fraction, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid money amount")
	}
	amount := Amount(w*100 + f)
	if negative {
		amount = -amount
	}
	return amount, nil
}

func (a Amount) String() string {
	negative := a < 0
	if negative {
		a = -a
	}
	value := fmt.Sprintf("%d.%02d", a/100, a%100)
	if negative {
		return "-" + value
	}
	return value
}

func (a Amount) MarshalJSON() ([]byte, error) { return json.Marshal(a.String()) }

func (a *Amount) UnmarshalJSON(data []byte) error {
	value := string(bytes.TrimSpace(data))
	if len(value) > 0 && value[0] == '"' {
		unquoted, err := strconv.Unquote(value)
		if err != nil {
			return err
		}
		value = unquoted
	}
	parsed, err := Parse(value)
	if err != nil {
		return err
	}
	*a = parsed
	return nil
}
