package centre

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Minor is an amount of money in integer minor units — paise in India,
// centavos in the Philippines, one hundredth of the major unit in both.
//
// Fee money is never held in a binary float anywhere in this tool. A course fee
// of ₹24,500 split three ways is 816,666 + 816,667 + 816,667 paise, and those
// three numbers add back to exactly 2,450,000. The same split in float64 does
// not add back, and a fee ledger whose installments do not sum to the fee is
// worse than no ledger at all.
//
// int64 paise overflows past about ₹92 quadrillion, which no coaching centre
// will reach.
type Minor int64

// Zero is the amount nothing.
const Zero Minor = 0

// ParseMinor reads an amount typed by a person — "24500", "24,500", "₹24,500",
// "24500.50", "-250.25" — into exact minor units. It takes at most two decimal
// places and refuses a third, because a third decimal place in a fee is a typo
// and silently dropping it loses the operator's money.
func ParseMinor(raw string) (Minor, error) {
	s := strings.TrimSpace(raw)
	for _, strip := range []string{"₹", "₱", "Rs.", "Rs", "INR", "PHP", "P", ",", " "} {
		s = strings.ReplaceAll(s, strip, "")
	}
	if s == "" {
		return 0, errors.New("that is not an amount")
	}
	negative := false
	switch s[0] {
	case '-':
		negative, s = true, s[1:]
	case '+':
		s = s[1:]
	}
	if s == "" {
		return 0, errors.New("that is not an amount")
	}

	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac {
		switch len(frac) {
		case 0:
			frac = "00"
		case 1:
			frac += "0"
		case 2:
			// exact
		default:
			return 0, fmt.Errorf("%q has more than two decimal places; money here is exact to the paise or centavo", raw)
		}
	} else {
		frac = "00"
	}

	var units int64
	for _, c := range whole + frac {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		next := units*10 + int64(c-'0')
		if next < units {
			return 0, fmt.Errorf("%q is too large an amount for this tool", raw)
		}
		units = next
	}
	if negative {
		units = -units
	}
	return Minor(units), nil
}

// String renders the amount in major units with two decimal places and no
// currency symbol — the symbol belongs to the centre's settings, not to the
// arithmetic. "1234.50", "-250.25", "0.00".
func (m Minor) String() string {
	units := int64(m)
	sign := ""
	if units < 0 {
		sign, units = "-", -units
	}
	return fmt.Sprintf("%s%d.%02d", sign, units/100, units%100)
}

// MarshalJSON writes the raw integer minor units, never a decimal string: the
// data file holds paise so that a reader cannot mistake it for a float.
func (m Minor) MarshalJSON() ([]byte, error) { return json.Marshal(int64(m)) }

// UnmarshalJSON accepts the integer minor units, and also a decimal string for
// a file somebody has edited by hand.
func (m *Minor) UnmarshalJSON(raw []byte) error {
	var units int64
	if err := json.Unmarshal(raw, &units); err == nil {
		*m = Minor(units)
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("could not read an amount from %s", string(raw))
	}
	parsed, err := ParseMinor(s)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// Currency is how amounts are shown. It changes nothing about the arithmetic,
// which is in minor units either way.
type Currency struct {
	Code   string `json:"code"`   // INR or PHP
	Symbol string `json:"symbol"` // ₹ or ₱
	Minor  string `json:"minor"`  // paise or centavos
}

// Currencies are the two markets this tool was written for.
func Currencies() []Currency {
	return []Currency{
		{Code: "INR", Symbol: "₹", Minor: "paise"},
		{Code: "PHP", Symbol: "₱", Minor: "centavos"},
	}
}

// ParseCurrency resolves a code to a currency. An unknown code is an error
// rather than a silent fallback, because showing ₹ against a peso figure is a
// quiet way to misstate somebody's fee.
func ParseCurrency(code string) (Currency, error) {
	want := strings.ToUpper(strings.TrimSpace(code))
	if want == "" {
		return Currencies()[0], nil
	}
	for _, c := range Currencies() {
		if c.Code == want {
			return c, nil
		}
	}
	return Currency{}, fmt.Errorf("%q is not a currency this tool shows: use INR or PHP", code)
}

// RoundingRule is the one sentence that decides where an indivisible remainder
// goes, stated here, shown in the interface and tested in money_test.go.
const RoundingRule = "An amount that does not divide evenly is split in whole minor units: " +
	"every installment gets the floor of total ÷ count, and the whole remainder is added to the FIRST installment. " +
	"The first installment is therefore the odd one and every later installment is identical, " +
	"and the installments always add back to exactly the total."

// SplitEvenly divides a total across count installments under RoundingRule.
//
// The remainder goes on the first installment rather than the last for a
// practical reason: the centre collects the odd paise at admission, when the
// student is standing at the desk, and every later figure it has to quote over
// the phone is a round one. The guarantee that matters either way is that the
// returned amounts sum to total exactly, which the test asserts across a range
// of totals and counts.
func SplitEvenly(total Minor, count int) ([]Minor, error) {
	if count < 1 {
		return nil, fmt.Errorf("a fee plan needs at least one installment, not %d", count)
	}
	if total < 0 {
		return nil, errors.New("a course fee cannot be negative")
	}
	each := int64(total) / int64(count)
	remainder := int64(total) % int64(count)
	out := make([]Minor, count)
	for i := range out {
		out[i] = Minor(each)
	}
	out[0] += Minor(remainder)
	return out, nil
}

// Sum adds amounts. It exists so that no caller writes its own loop and gets
// the empty case wrong.
func Sum(amounts ...Minor) Minor {
	var total Minor
	for _, a := range amounts {
		total += a
	}
	return total
}
