package centre

import (
	"strings"
	"testing"
)

func attendance(id string, on Date, sessions, attended int) Entry {
	return Entry{StudentID: id, Kind: KindAttendance, OnDate: on, Sessions: sessions, Attended: attended}
}

func test(id string, on Date, name string, score, max int) Entry {
	return Entry{StudentID: id, Kind: KindTest, OnDate: on, TestName: name, Score: score, MaxScore: max}
}

func signalByKey(t *testing.T, a Assessment, key string) Signal {
	t.Helper()
	for _, s := range a.Signals {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("there is no %q signal in the assessment", key)
	return Signal{}
}

func TestSignals(t *testing.T) {
	cases := []struct {
		name string
		key  string
		// tune lets a case change a threshold before the signals are run.
		tune       func(p *Params)
		setup      func(t *testing.T, r *Register, id string)
		wantStatus string
		// wantObserved are substrings the observed line must contain, so the
		// underlying values really do reach the operator.
		wantObserved []string
		wantDetail   []string
	}{
		{
			name: "no attendance data at all reports no data, never a low risk",
			key:  "attendance",
			setup: func(t *testing.T, r *Register, id string) {
				// A student with fees and tests, and not one attendance row.
				mustAppend(t, r, plan(id, day(-90), inst("1st", day(30), 500000)))
				mustAppend(t, r, test(id, day(-20), "Unit 1", 80, 100))
			},
			wantStatus:   StatusNoData,
			wantObserved: []string{"no attendance data loaded"},
			wantDetail:   []string{"means nothing at all"},
		},
		{
			name: "attendance that exists only outside the window says so, and names the last record",
			key:  "attendance",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, attendance(id, day(-200), 20, 19))
			},
			wantStatus:   StatusNoData,
			wantObserved: []string{"no attendance recorded in this window"},
			wantDetail:   []string{day(-200).String(), "outside the 30 days window"},
		},
		{
			name: "attendance below the floor fires and prints the count it was measured on",
			key:  "attendance",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, attendance(id, day(-20), 13, 7))
				mustAppend(t, r, attendance(id, day(-5), 13, 7))
			},
			wantStatus:   StatusFired,
			wantObserved: []string{"53.8%", "14 of 26 sessions", "last 30 days"},
			wantDetail:   []string{"Floor set at 60%"},
		},
		{
			name: "attendance on the floor does not fire",
			key:  "attendance",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, attendance(id, day(-5), 10, 6))
			},
			wantStatus:   StatusClear,
			wantObserved: []string{"60.0%"},
		},
		{
			name: "a centre that sets a stricter floor sees the same student fire",
			key:  "attendance",
			tune: func(p *Params) { p.AttendanceFloorPct = 75 },
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, attendance(id, day(-5), 10, 7))
			},
			wantStatus:   StatusFired,
			wantObserved: []string{"70.0%"},
			wantDetail:   []string{"Floor set at 75%"},
		},
		{
			name: "too few tests reports no data, not a steady student",
			key:  "tests",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, test(id, day(-30), "Unit 1", 70, 100))
				mustAppend(t, r, test(id, day(-20), "Unit 2", 65, 100))
				mustAppend(t, r, test(id, day(-10), "Unit 3", 40, 100))
			},
			wantStatus:   StatusNoData,
			wantObserved: []string{"3 test scores recorded", "needs 4"},
			wantDetail:   []string{"Unit 3"},
		},
		{
			name: "a fall of more than the threshold fires, with both averages printed",
			key:  "tests",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, test(id, day(-40), "Unit 1", 80, 100))
				mustAppend(t, r, test(id, day(-30), "Unit 2", 80, 100))
				mustAppend(t, r, test(id, day(-20), "Unit 3", 66, 100))
				mustAppend(t, r, test(id, day(-10), "Unit 4", 65, 100))
			},
			wantStatus:   StatusFired,
			wantObserved: []string{"down 18%", "80.0%", "65.5%"},
			wantDetail:   []string{"earlier · Unit 1", "recent · Unit 4"},
		},
		{
			name: "a fall smaller than the threshold does not fire",
			key:  "tests",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, test(id, day(-40), "Unit 1", 80, 100))
				mustAppend(t, r, test(id, day(-30), "Unit 2", 80, 100))
				mustAppend(t, r, test(id, day(-20), "Unit 3", 75, 100))
				mustAppend(t, r, test(id, day(-10), "Unit 4", 73, 100))
			},
			wantStatus:   StatusClear,
			wantObserved: []string{"down 7%"},
		},
		{
			name: "an improvement is not a fall",
			key:  "tests",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, test(id, day(-40), "Unit 1", 40, 100))
				mustAppend(t, r, test(id, day(-30), "Unit 2", 45, 100))
				mustAppend(t, r, test(id, day(-20), "Unit 3", 60, 100))
				mustAppend(t, r, test(id, day(-10), "Unit 4", 70, 100))
			},
			wantStatus:   StatusClear,
			wantObserved: []string{"no fall", "42.5%", "65.0%"},
		},
		{
			name: "tests out of different totals are compared as percentages",
			key:  "tests",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, test(id, day(-40), "Weekly", 20, 25))  // 80%
				mustAppend(t, r, test(id, day(-30), "Monthly", 40, 50)) // 80%
				mustAppend(t, r, test(id, day(-20), "Weekly", 10, 25))  // 40%
				mustAppend(t, r, test(id, day(-10), "Monthly", 20, 50)) // 40%
			},
			wantStatus:   StatusFired,
			wantObserved: []string{"down 50%", "80.0%", "40.0%"},
		},
		{
			name: "no fee plan reports no data, not a student who owes nothing",
			key:  "fee",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, receipt(id, day(-5), 250000))
			},
			wantStatus:   StatusNoData,
			wantObserved: []string{"no fee plan recorded"},
			wantDetail:   []string{"Nothing is known about what this student owes"},
		},
		{
			name: "overdue installments at the threshold fire, naming each one",
			key:  "fee",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-120),
					inst("1st", day(-90), 500000),
					inst("2nd", day(-60), 500000),
					inst("3rd", day(-30), 500000)))
				mustAppend(t, r, receipt(id, day(-85), 500000))
			},
			wantStatus:   StatusFired,
			wantObserved: []string{"2 installments overdue", "₹10000.00 short"},
			wantDetail:   []string{"2nd: due " + day(-60).String(), "60 days late"},
		},
		{
			name: "one overdue installment is below the default threshold",
			key:  "fee",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-120), inst("1st", day(-30), 500000)))
			},
			wantStatus:   StatusClear,
			wantObserved: []string{"1 installment overdue"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, id := fixture(t)
			if c.tune != nil {
				c.tune(&r.Params)
			}
			c.setup(t, r, id)
			a := r.Assess(id, day(0))
			got := signalByKey(t, a, c.key)

			if got.Status != c.wantStatus {
				t.Errorf("status = %q, want %q (observed: %q)", got.Status, c.wantStatus, got.Observed)
			}
			for _, fragment := range c.wantObserved {
				if !strings.Contains(got.Observed, fragment) {
					t.Errorf("observed = %q, want it to contain %q", got.Observed, fragment)
				}
			}
			joined := strings.Join(got.Detail, "\n")
			for _, fragment := range c.wantDetail {
				if !strings.Contains(joined, fragment) {
					t.Errorf("detail = %q, want it to contain %q", joined, fragment)
				}
			}
			// Trap 10: a verdict always travels with the rule it came from.
			if strings.TrimSpace(got.Threshold) == "" {
				t.Error("the signal has no threshold text, so nobody can see why it fired")
			}
			if strings.TrimSpace(got.Param) == "" {
				t.Error("the signal does not name the parameter that would change it")
			}
		})
	}
}

// TestAssessmentWithNoDataIsNeverAnAllClear is the trap-11 case the brief
// names: a student with no attendance data must not read as a safe student.
func TestAssessmentWithNoDataIsNeverAnAllClear(t *testing.T) {
	r, id := fixture(t)
	// Fees in good order, tests in good order, no attendance at all.
	mustAppend(t, r, plan(id, day(-90), inst("1st", day(-30), 500000), inst("2nd", day(30), 500000)))
	mustAppend(t, r, receipt(id, day(-28), 500000))
	mustAppend(t, r, test(id, day(-40), "Unit 1", 70, 100))
	mustAppend(t, r, test(id, day(-30), "Unit 2", 72, 100))
	mustAppend(t, r, test(id, day(-20), "Unit 3", 71, 100))
	mustAppend(t, r, test(id, day(-10), "Unit 4", 74, 100))

	a := r.Assess(id, day(0))
	if a.Flagged {
		t.Error("nothing fired, so the student is not flagged")
	}
	if a.Complete {
		t.Error("the assessment is missing attendance, so it is not complete")
	}
	if a.NoData != 1 || len(a.Missing) != 1 {
		t.Fatalf("noData = %d missing = %v, want exactly one gap", a.NoData, a.Missing)
	}
	if !strings.Contains(a.Headline, "Incomplete") || !strings.Contains(a.Headline, "not an all-clear") {
		t.Errorf("headline = %q; an incomplete assessment must say so in the headline", a.Headline)
	}
	if !strings.Contains(a.Missing[0], "Attendance") {
		t.Errorf("missing = %v, want the attendance gap named", a.Missing)
	}
	if !strings.Contains(a.Disclaimer, "not a prediction") {
		t.Errorf("disclaimer = %q", a.Disclaimer)
	}
}

func TestAssessmentWithNothingAtAll(t *testing.T) {
	r, id := fixture(t)
	a := r.Assess(id, day(0))
	if a.NoData != 3 || a.Complete || a.Flagged {
		t.Fatalf("a student with no data at all: noData=%d complete=%v flagged=%v", a.NoData, a.Complete, a.Flagged)
	}
	if !strings.Contains(a.Headline, "no data here at all") {
		t.Errorf("headline = %q, want it to say there is no data", a.Headline)
	}
}

// TestFlagIsTransparent walks the brief's own example: three installments
// overdue, attendance in the fifties, test scores down — and checks that what
// comes back is the three signals with their numbers, and a flag that names the
// rule it used.
func TestFlagIsTransparent(t *testing.T) {
	r, id := fixture(t)
	mustAppend(t, r, plan(id, day(-150),
		inst("1st", day(-120), 400000),
		inst("2nd", day(-90), 400000),
		inst("3rd", day(-60), 400000),
		inst("4th", day(-30), 400000)))
	mustAppend(t, r, receipt(id, day(-118), 400000))
	mustAppend(t, r, attendance(id, day(-25), 13, 7))
	mustAppend(t, r, attendance(id, day(-5), 13, 7))
	mustAppend(t, r, test(id, day(-40), "Unit 1", 80, 100))
	mustAppend(t, r, test(id, day(-30), "Unit 2", 80, 100))
	mustAppend(t, r, test(id, day(-20), "Unit 3", 66, 100))
	mustAppend(t, r, test(id, day(-10), "Unit 4", 65, 100))

	a := r.Assess(id, day(0))
	if !a.Flagged || a.Fired != 3 || !a.Complete {
		t.Fatalf("fired=%d flagged=%v complete=%v, want all three fired on complete data", a.Fired, a.Flagged, a.Complete)
	}
	if !strings.Contains(a.Headline, "3 signals fired") || !strings.Contains(a.Headline, "flags at 2 signals") {
		t.Errorf("headline = %q, want the count fired and the threshold it was measured against", a.Headline)
	}
	one := strings.Join([]string{
		signalByKey(t, a, "fee").Observed,
		signalByKey(t, a, "attendance").Observed,
		signalByKey(t, a, "tests").Observed,
	}, " · ")
	for _, fragment := range []string{"3 installments overdue", "53.8%", "down 18%"} {
		if !strings.Contains(one, fragment) {
			t.Errorf("the three observed lines (%q) should contain %q", one, fragment)
		}
	}
}

func TestFlagAtSignalsIsTheCentresOwnChoice(t *testing.T) {
	r, id := fixture(t)
	mustAppend(t, r, plan(id, day(-120), inst("1st", day(-90), 500000), inst("2nd", day(-60), 500000)))
	mustAppend(t, r, attendance(id, day(-5), 10, 9))
	mustAppend(t, r, test(id, day(-40), "Unit 1", 70, 100))
	mustAppend(t, r, test(id, day(-30), "Unit 2", 70, 100))
	mustAppend(t, r, test(id, day(-20), "Unit 3", 69, 100))
	mustAppend(t, r, test(id, day(-10), "Unit 4", 71, 100))

	if a := r.Assess(id, day(0)); a.Fired != 1 || a.Flagged {
		t.Fatalf("at the default of 2 signals: fired=%d flagged=%v", a.Fired, a.Flagged)
	}
	r.Params.FlagAtSignals = 1
	if a := r.Assess(id, day(0)); !a.Flagged {
		t.Error("a centre that flags at one signal should see this student flagged")
	}
}

func TestParamsValidate(t *testing.T) {
	cases := []struct {
		name string
		tune func(p *Params)
		ok   bool
	}{
		{"the defaults", func(p *Params) {}, true},
		{"a hundred per cent attendance floor", func(p *Params) { p.AttendanceFloorPct = 100 }, true},
		{"a zero attendance floor", func(p *Params) { p.AttendanceFloorPct = 0 }, false},
		{"flagging at four of three signals", func(p *Params) { p.FlagAtSignals = 4 }, false},
		{"a negative grace period", func(p *Params) { p.GraceDays = -1 }, false},
		{"no overdue threshold", func(p *Params) { p.OverdueInstallments = 0 }, false},
		{"a dialling code with a plus in it", func(p *Params) { p.CountryCode = "+91" }, false},
		{"the Philippine dialling code", func(p *Params) { p.CountryCode = "63" }, true},
	}
	for _, c := range cases {
		p := DefaultParams()
		c.tune(&p)
		err := p.Validate()
		if c.ok && err != nil {
			t.Errorf("%s should be accepted: %v", c.name, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%s should be refused", c.name)
		}
	}
}

func TestParamsNormaliseRepairsAZeroedFile(t *testing.T) {
	got := Params{}.Normalise()
	if err := got.Validate(); err != nil {
		t.Fatalf("a zeroed params struct should normalise to something valid: %v", err)
	}
	if got.AttendanceFloorPct != DefaultParams().AttendanceFloorPct {
		t.Errorf("attendance floor = %d, want the default", got.AttendanceFloorPct)
	}
	if got.Currency.Code != "INR" {
		t.Errorf("currency = %+v, want the default", got.Currency)
	}
}

func TestEveryParamHasAStatedBasis(t *testing.T) {
	// Trap 3 in a tool with no statute behind it: every threshold still has to
	// say where it came from, and here that is always "we chose it".
	for _, b := range Bases() {
		if strings.TrimSpace(b.Where) == "" {
			t.Errorf("%s has no basis stated", b.Param)
		}
	}
	if len(Bases()) != 8 {
		t.Errorf("Bases() describes %d parameters; keep it in step with Params", len(Bases()))
	}
}
