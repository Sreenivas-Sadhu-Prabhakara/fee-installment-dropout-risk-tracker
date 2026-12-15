package centre

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"2026-07-05", "2026-07-05", false},
		{"  2026-07-05  ", "2026-07-05", false},
		{"", "", false}, // "no date recorded" is a real answer
		{"2028-02-29", "2028-02-29", false},
		{"2027-02-29", "", true}, // not a leap year, and must not become March
		{"2026-02-30", "", true},
		{"2026-13-01", "", true},
		{"05-07-2026", "", true},
		{"2026/07/05", "", true},
		{"tomorrow", "", true},
	}
	for _, c := range cases {
		got, err := ParseDate(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseDate(%q) = %s, wanted an error", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseDate(%q): %v", c.raw, err)
			continue
		}
		if got.String() != c.want {
			t.Errorf("ParseDate(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

func TestAddMonthsClampsToTheEndOfTheMonth(t *testing.T) {
	cases := []struct {
		from   string
		months int
		want   string
	}{
		{"2026-01-31", 1, "2026-02-28"},
		{"2028-01-31", 1, "2028-02-29"},
		{"2026-01-31", 3, "2026-04-30"},
		{"2026-07-05", 1, "2026-08-05"},
		{"2026-12-05", 1, "2027-01-05"},
		{"2026-03-15", -1, "2026-02-15"},
		{"2026-01-15", -1, "2025-12-15"},
		{"2026-03-31", -1, "2026-02-28"},
		{"2026-07-05", 0, "2026-07-05"},
	}
	for _, c := range cases {
		if got := AddMonths(MustParseDate(c.from), c.months); got.String() != c.want {
			t.Errorf("AddMonths(%s, %d) = %s, want %s", c.from, c.months, got, c.want)
		}
	}
}

func TestDaysBetweenCrossesALeapDay(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2028-02-28", "2028-03-01", 2}, // 2028 is a leap year
		{"2027-02-28", "2027-03-01", 1},
		{"2026-07-05", "2026-07-05", 0},
		{"2026-07-05", "2026-07-04", -1},
	}
	for _, c := range cases {
		if got := DaysBetween(MustParseDate(c.a), MustParseDate(c.b)); got != c.want {
			t.Errorf("DaysBetween(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if got := DaysBetween(Date{}, MustParseDate("2026-07-05")); got != 0 {
		t.Errorf("a date nobody recorded is not a distance: got %d", got)
	}
}

func TestDateJSON(t *testing.T) {
	raw, err := json.Marshal(struct {
		On Date `json:"on"`
	}{MustParseDate("2026-07-05")})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(raw) != `{"on":"2026-07-05"}` {
		t.Errorf("marshalled to %s", raw)
	}

	var back struct {
		On Date `json:"on"`
	}
	if err := json.Unmarshal([]byte(`{"on":""}`), &back); err != nil || !back.On.Zero() {
		t.Errorf("an empty date should unmarshal to the zero date: %v %v", back.On, err)
	}
	// The object form an older build of the tool would have written.
	if err := json.Unmarshal([]byte(`{"on":{"year":2026,"month":7,"day":5}}`), &back); err != nil {
		t.Fatalf("unmarshal of the object form: %v", err)
	}
	if back.On.String() != "2026-07-05" {
		t.Errorf("the object form came back as %s", back.On)
	}
	if err := json.Unmarshal([]byte(`{"on":"2026-02-30"}`), &back); err == nil {
		t.Error("an impossible date in a data file should be refused, not normalised")
	}
}

func TestDaysInMonth(t *testing.T) {
	cases := []struct {
		year  int
		month time.Month
		want  int
	}{
		{2026, time.February, 28},
		{2028, time.February, 29},
		{2000, time.February, 29},
		{1900, time.February, 28},
		{2026, time.April, 30},
		{2026, time.December, 31},
	}
	for _, c := range cases {
		if got := DaysInMonth(c.year, c.month); got != c.want {
			t.Errorf("DaysInMonth(%d, %s) = %d, want %d", c.year, c.month, got, c.want)
		}
	}
}
