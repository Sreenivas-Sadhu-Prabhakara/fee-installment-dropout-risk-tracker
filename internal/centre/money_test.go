package centre

import "testing"

func TestParseMinor(t *testing.T) {
	cases := []struct {
		raw     string
		want    Minor
		wantErr bool
	}{
		{"0", 0, false},
		{"1", 100, false},
		{"24500", 2450000, false},
		{"24,500", 2450000, false},
		{"₹24,500", 2450000, false},
		{"₱12,000.50", 1200050, false},
		{"Rs. 7500", 750000, false},
		{"7500.5", 750050, false},
		{"7500.05", 750005, false},
		{".75", 75, false},
		{"-250.25", -25025, false},
		{"+99", 9900, false},
		// A third decimal place in a fee is a typo, and dropping it quietly
		// loses the operator's money.
		{"100.005", 0, true},
		{"", 0, true},
		{"abc", 0, true},
		{"12.3.4", 0, true},
		{"1e5", 0, true},
	}
	for _, c := range cases {
		got, err := ParseMinor(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseMinor(%q) = %d, wanted an error", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseMinor(%q): %v", c.raw, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseMinor(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
}

func TestMinorString(t *testing.T) {
	cases := []struct {
		in   Minor
		want string
	}{
		{0, "0.00"},
		{5, "0.05"},
		{50, "0.50"},
		{2450000, "24500.00"},
		{1200050, "12000.50"},
		{-25025, "-250.25"},
		{-5, "-0.05"},
	}
	for _, c := range cases {
		if got := c.in.String(); got != c.want {
			t.Errorf("Minor(%d).String() = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestSplitEvenlyRoundingRule pins RoundingRule: the floor to every
// installment, the whole remainder on the FIRST one, and the parts always
// adding back to exactly the total.
func TestSplitEvenlyRoundingRule(t *testing.T) {
	cases := []struct {
		name  string
		total Minor
		count int
		want  []Minor
	}{
		{"divides evenly", 2400000, 3, []Minor{800000, 800000, 800000}},
		{
			// ₹24,500 over three: 816,666.66… paise each. The floor is
			// 816,666 and the two spare paise go on the first installment.
			name:  "two paise left over go on the first installment",
			total: 2450000, count: 3,
			want: []Minor{816668, 816666, 816666},
		},
		{"one paisa over two", 1, 2, []Minor{1, 0}},
		{"one installment takes the lot", 999999, 1, []Minor{999999}},
		{
			name:  "seven thousand over four",
			total: 700001, count: 4,
			want: []Minor{175001, 175000, 175000, 175000},
		},
		{"nothing over three", 0, 3, []Minor{0, 0, 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := SplitEvenly(c.total, c.count)
			if err != nil {
				t.Fatalf("SplitEvenly: %v", err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %d installments, want %d", len(got), len(c.want))
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("installment %d = %d, want %d", i+1, got[i], c.want[i])
				}
			}
			if sum := Sum(got...); sum != c.total {
				t.Errorf("the installments sum to %d, not the total %d — the whole point of the rule", sum, c.total)
			}
		})
	}
}

// TestSplitEvenlyAlwaysSumsBack sweeps a range rather than trusting the six
// cases above: whatever the total and the count, the parts add back exactly.
func TestSplitEvenlyAlwaysSumsBack(t *testing.T) {
	for total := Minor(0); total <= 2000; total += 7 {
		for count := 1; count <= 13; count++ {
			parts, err := SplitEvenly(total, count)
			if err != nil {
				t.Fatalf("SplitEvenly(%d, %d): %v", total, count, err)
			}
			if sum := Sum(parts...); sum != total {
				t.Fatalf("SplitEvenly(%d, %d) sums to %d", total, count, sum)
			}
			// Every installment after the first is identical, which is the
			// readable half of the rule.
			for i := 2; i < len(parts); i++ {
				if parts[i] != parts[1] {
					t.Fatalf("SplitEvenly(%d, %d): installment %d (%d) differs from installment 2 (%d)",
						total, count, i+1, parts[i], parts[1])
				}
			}
		}
	}
}

func TestSplitEvenlyRefuses(t *testing.T) {
	if _, err := SplitEvenly(1000, 0); err == nil {
		t.Error("a plan with no installments should be refused")
	}
	if _, err := SplitEvenly(-1, 2); err == nil {
		t.Error("a negative course fee should be refused")
	}
}

func TestParseCurrency(t *testing.T) {
	if c, err := ParseCurrency("php"); err != nil || c.Symbol != "₱" || c.Minor != "centavos" {
		t.Errorf("ParseCurrency(php) = %+v, %v", c, err)
	}
	if c, err := ParseCurrency(""); err != nil || c.Code != "INR" {
		t.Errorf("an empty currency should default to INR, got %+v, %v", c, err)
	}
	if _, err := ParseCurrency("USD"); err == nil {
		t.Error("an unknown currency should be refused, not shown with the wrong symbol")
	}
}
