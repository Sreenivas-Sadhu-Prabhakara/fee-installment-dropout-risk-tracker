package centre

import (
	"fmt"
	"strings"
)

// Params are the thresholds that decide when a signal fires.
//
// Every one of them is the centre's own policy. **No law, board or regulator
// sets any of these figures**, and this tool does not pretend otherwise: there
// is no statute behind "three installments overdue" or "attendance under sixty
// per cent". They are starting points a principal can argue with, and the whole
// point of keeping them here, in one struct, editable from the interface, is
// that a centre can change them and see immediately which students that moves.
//
// The figures are also not calibrated against anything. Nobody has tested them
// against real dropout outcomes — not on this centre's students, not on
// anybody's — so a flag raised by these thresholds is a prompt to go and talk
// to a student, and it is nothing else.
type Params struct {
	CentreName string   `json:"centreName"`
	Currency   Currency `json:"currency"`
	// CountryCode completes a phone number typed without one, when a message
	// link is built. 91 for India, 63 for the Philippines.
	CountryCode string `json:"countryCode"`

	// Fee signal.
	GraceDays           int `json:"graceDays"`           // days after the due date before an installment counts overdue
	OverdueInstallments int `json:"overdueInstallments"` // fire at this many overdue installments

	// Attendance signal.
	AttendanceWindowDays int `json:"attendanceWindowDays"` // how far back attendance is counted
	AttendanceFloorPct   int `json:"attendanceFloorPct"`   // fire below this attendance percentage

	// Test signal.
	TestsPerSide int `json:"testsPerSide"` // how many recent tests are compared with how many before them
	TestDropPct  int `json:"testDropPct"`  // fire at this relative fall in the average, in per cent

	// How many signals have to fire before the student is flagged.
	FlagAtSignals int `json:"flagAtSignals"`
}

// DefaultParams are the starting thresholds. Each is a round number a human
// chose, documented in the interface as this tool's own convention.
func DefaultParams() Params {
	return Params{
		CentreName:           "",
		Currency:             Currencies()[0],
		CountryCode:          "91",
		GraceDays:            0,
		OverdueInstallments:  2,
		AttendanceWindowDays: 30,
		AttendanceFloorPct:   60,
		TestsPerSide:         2,
		TestDropPct:          15,
		FlagAtSignals:        2,
	}
}

// Validate refuses a threshold that would make the assessment meaningless, and
// says why in words the person at the form can act on.
func (p Params) Validate() error {
	if p.GraceDays < 0 || p.GraceDays > 365 {
		return fmt.Errorf("a grace period of %d days is not a grace period; use 0 to 365", p.GraceDays)
	}
	if p.OverdueInstallments < 1 || p.OverdueInstallments > 60 {
		return fmt.Errorf("the overdue-installment threshold must be between 1 and 60, not %d", p.OverdueInstallments)
	}
	if p.AttendanceWindowDays < 1 || p.AttendanceWindowDays > 730 {
		return fmt.Errorf("the attendance window must be between 1 and 730 days, not %d", p.AttendanceWindowDays)
	}
	if p.AttendanceFloorPct < 1 || p.AttendanceFloorPct > 100 {
		return fmt.Errorf("the attendance floor must be between 1 and 100 per cent, not %d", p.AttendanceFloorPct)
	}
	if p.TestsPerSide < 1 || p.TestsPerSide > 20 {
		return fmt.Errorf("the tool compares between 1 and 20 tests a side, not %d", p.TestsPerSide)
	}
	if p.TestDropPct < 1 || p.TestDropPct > 100 {
		return fmt.Errorf("the test-drop threshold must be between 1 and 100 per cent, not %d", p.TestDropPct)
	}
	if p.FlagAtSignals < 1 || p.FlagAtSignals > 3 {
		return fmt.Errorf("there are three signals, so flag at 1, 2 or 3 of them, not %d", p.FlagAtSignals)
	}
	if cc := onlyDigits(p.CountryCode); cc == "" || len(cc) > 4 || cc != strings.TrimSpace(p.CountryCode) {
		return fmt.Errorf("%q is not a dialling code; give the digits only, such as 91 or 63", p.CountryCode)
	}
	if len(p.CentreName) > 120 {
		return fmt.Errorf("the centre name is %d characters; keep it under 120", len(p.CentreName))
	}
	return nil
}

// Normalise fills in anything a hand-edited data file left out, so that an
// older or partly-written file opens with sane thresholds rather than zeroes
// that would flag every student at once.
func (p Params) Normalise() Params {
	d := DefaultParams()
	if p.OverdueInstallments <= 0 {
		p.OverdueInstallments = d.OverdueInstallments
	}
	if p.AttendanceWindowDays <= 0 {
		p.AttendanceWindowDays = d.AttendanceWindowDays
	}
	if p.AttendanceFloorPct <= 0 {
		p.AttendanceFloorPct = d.AttendanceFloorPct
	}
	if p.TestsPerSide <= 0 {
		p.TestsPerSide = d.TestsPerSide
	}
	if p.TestDropPct <= 0 {
		p.TestDropPct = d.TestDropPct
	}
	if p.FlagAtSignals <= 0 {
		p.FlagAtSignals = d.FlagAtSignals
	}
	if p.GraceDays < 0 {
		p.GraceDays = 0
	}
	if p.Currency.Code == "" {
		p.Currency = d.Currency
	} else if c, err := ParseCurrency(p.Currency.Code); err == nil {
		p.Currency = c
	}
	if onlyDigits(p.CountryCode) == "" {
		p.CountryCode = d.CountryCode
	} else {
		p.CountryCode = onlyDigits(p.CountryCode)
	}
	p.CentreName = strings.TrimSpace(p.CentreName)
	return p
}

// Basis is where a figure in this tool comes from, so the interface can show it
// against the number rather than leaving a reader to assume a rule exists.
type Basis struct {
	Param string `json:"param"`
	Label string `json:"label"`
	Where string `json:"where"`
}

// Bases describes every threshold. All of them say the same thing, which is
// the honest answer: this tool made the number up and the centre owns it.
func Bases() []Basis {
	return []Basis{
		{"graceDays", "Grace days after a due date",
			"This centre's own policy. No rule sets a grace period on a private course fee."},
		{"overdueInstallments", "Overdue installments that fire the fee signal",
			"This tool's own convention, chosen as a round number. Not calibrated against any outcome."},
		{"attendanceWindowDays", "Days of attendance counted",
			"This tool's own convention. Thirty days is roughly a month of classes; change it to your batch's rhythm."},
		{"attendanceFloorPct", "Attendance below which the attendance signal fires",
			"This centre's own policy. Some boards and scholarship schemes set attendance minima for their own purposes; this tool quotes none of them and asserts no link to any of them."},
		{"testsPerSide", "Tests compared on each side of the trend",
			"This tool's own convention. Two against two is the smallest comparison that is not one bad day."},
		{"testDropPct", "Fall in the test average that fires the test signal",
			"This tool's own convention, as a relative fall in the average. Not calibrated against any outcome."},
		{"countryCode", "Dialling code added to a number typed without one",
			"Yours to set. 91 for India, 63 for the Philippines. A wrong code messages a stranger, so the interface shows the completed number before you open a link."},
		{"flagAtSignals", "Signals that have to fire before a student is flagged",
			"This tool's own convention. Two of three keeps a single late installment from flagging a student who is otherwise fine."},
	}
}
