package centre

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Signal statuses. "no-data" is a first-class answer and never collapses into
// "clear": a student nobody has recorded attendance for has not got good
// attendance, and saying so is the whole difference between a useful tool and
// a dangerous one.
const (
	StatusFired  = "fired"
	StatusClear  = "clear"
	StatusNoData = "no-data"
)

// Signal is one check, shown with everything needed to argue with it: the rule
// as the centre configured it, the values it was measured against, and the
// window it looked at.
//
// There is deliberately no weight, no score and no contribution figure. A
// signal fired or it did not, and the numbers behind it are printed.
type Signal struct {
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Threshold string   `json:"threshold"`
	Param     string   `json:"param"`
	Observed  string   `json:"observed"`
	Detail    []string `json:"detail"`
	Window    string   `json:"window"`
}

// Fired is a small helper for the interface and the tests.
func (s Signal) Fired() bool { return s.Status == StatusFired }

// Assessment is the whole answer about one student on one day.
//
// Read what is NOT here. There is no risk score, no percentage, no band, no
// ranking against other students and no probability of anything. The tool has
// no dropout outcomes to have learned from — not this centre's, not anybody's
// — so it cannot and does not say how likely a student is to leave. It says
// which of three signals fired, on thresholds the centre set, against values it
// prints.
type Assessment struct {
	StudentID     string   `json:"studentId"`
	AsOf          Date     `json:"asOf"`
	Signals       []Signal `json:"signals"`
	Fired         int      `json:"fired"`
	NoData        int      `json:"noData"`
	FlagAtSignals int      `json:"flagAtSignals"`
	Flagged       bool     `json:"flagged"`

	// Complete is false when any signal had no data to work with. An
	// incomplete assessment is never a reassuring one.
	Complete bool     `json:"complete"`
	Missing  []string `json:"missing"`

	Headline   string `json:"headline"`
	Disclaimer string `json:"disclaimer"`
}

// Disclaimer is printed with every assessment, in the interface and in the
// export, in these words.
const Disclaimer = "This is not a prediction and not a probability. " +
	"It is three signals measured against thresholds this centre set itself, and it has never been " +
	"checked against real dropout outcomes. Nothing here says a student will leave, and a student " +
	"with no signal fired may still be about to go. Treat a flag as a reason to have a conversation."

// Assess runs the three signals for one student. Everything it uses is
// replayed from the ledger; nothing is stored.
func (r *Register) Assess(studentID string, asOf Date) Assessment {
	if asOf.Zero() {
		asOf = Today()
	}
	out := Assessment{
		StudentID:     studentID,
		AsOf:          asOf,
		FlagAtSignals: r.Params.FlagAtSignals,
		Missing:       []string{},
		Disclaimer:    Disclaimer,
	}
	entries := r.Live(studentID)
	out.Signals = []Signal{
		r.feeSignal(studentID, asOf),
		r.attendanceSignal(entries, asOf),
		r.testSignal(entries, asOf),
	}
	for _, s := range out.Signals {
		switch s.Status {
		case StatusFired:
			out.Fired++
		case StatusNoData:
			out.NoData++
			out.Missing = append(out.Missing, s.Name+" — "+s.Observed)
		}
	}
	out.Complete = out.NoData == 0
	out.Flagged = out.Fired >= out.FlagAtSignals

	switch {
	case out.Flagged:
		out.Headline = fmt.Sprintf("Flagged: %s fired, and this centre flags at %s",
			plural(out.Fired, "signal", "signals"), plural(out.FlagAtSignals, "signal", "signals"))
	case out.NoData == len(out.Signals):
		out.Headline = "Not assessed: there is no data here at all — no fee plan, no attendance, no test scores"
	case out.NoData > 0 && out.Fired > 0:
		out.Headline = fmt.Sprintf("Incomplete, and below the flag: %s fired, %s could not be measured",
			plural(out.Fired, "signal", "signals"), plural(out.NoData, "signal", "signals"))
	case out.NoData > 0:
		out.Headline = fmt.Sprintf("Incomplete: no signal fired, but %s could not be measured — this is not an all-clear",
			plural(out.NoData, "signal", "signals"))
	default:
		out.Headline = "No signal fired on the thresholds this centre set"
	}
	return out
}

// feeSignal counts overdue installments. A student with no fee plan in force
// reports no data, because a student nobody has given a schedule is not a
// student who owes nothing.
func (r *Register) feeSignal(studentID string, asOf Date) Signal {
	p := r.Params
	grace := ""
	if p.GraceDays > 0 {
		grace = fmt.Sprintf(", after %s grace", plural(p.GraceDays, "day", "days"))
	}
	s := Signal{
		Key:       "fee",
		Name:      "Overdue installments",
		Param:     "overdueInstallments",
		Threshold: fmt.Sprintf("fires at %s overdue%s", plural(p.OverdueInstallments, "installment", "installments"), grace),
		Window:    "the whole fee plan in force on " + asOf.String(),
	}
	fee := r.FeeStateFor(studentID, asOf)
	if !fee.HasPlan {
		s.Status = StatusNoData
		if fee.PlanRevisions > 0 {
			s.Observed = "no fee plan has taken effect yet on " + asOf.String()
		} else {
			s.Observed = "no fee plan recorded for this student"
		}
		s.Detail = []string{
			"Nothing is known about what this student owes. Received so far: " + p.Money(fee.Received) + ".",
			"Add a fee plan before reading anything into this student's payments.",
		}
		return s
	}

	s.Observed = fmt.Sprintf("%s overdue · %s short",
		plural(fee.OverdueCount, "installment", "installments"), p.Money(fee.OverdueAmount))
	s.Detail = []string{
		fmt.Sprintf("Fallen due by %s: %s. Received: %s. Refunded: %s. Outstanding: %s.",
			asOf, p.Money(fee.Billed), p.Money(fee.Received), p.Money(fee.Refunded), p.Money(fee.Outstanding)),
	}
	for _, inst := range fee.Installments {
		if !inst.Overdue {
			continue
		}
		s.Detail = append(s.Detail, fmt.Sprintf("%s: due %s, %s of %s paid, %s short, %s late",
			labelOr(inst), inst.DueOn, p.Money(inst.Allocated), p.Money(inst.Amount),
			p.Money(inst.Shortfall), plural(inst.DaysOverdue, "day", "days")))
	}
	if fee.Withdrawn {
		s.Detail = append(s.Detail, fmt.Sprintf("Withdrew on %s; %s falling due afterwards (%s) are out of the totals.",
			fee.WithdrawnOn, plural(fee.CancelledCount, "installment", "installments"), p.Money(fee.CancelledAmount)))
	}
	if fee.OverdueCount >= p.OverdueInstallments {
		s.Status = StatusFired
	} else {
		s.Status = StatusClear
	}
	return s
}

// attendanceSignal measures the window the centre set. An empty window is no
// data, not good attendance.
func (r *Register) attendanceSignal(entries []Entry, asOf Date) Signal {
	p := r.Params
	from := AddDays(asOf, -(p.AttendanceWindowDays - 1))
	s := Signal{
		Key:       "attendance",
		Name:      "Attendance",
		Param:     "attendanceFloorPct",
		Threshold: fmt.Sprintf("fires below %d%% over the last %s", p.AttendanceFloorPct, plural(p.AttendanceWindowDays, "day", "days")),
		Window:    from.String() + " to " + asOf.String(),
	}

	var sessions, attended, everSessions int
	last := Date{}
	for _, e := range entries {
		if e.Kind != KindAttendance || e.OnDate.After(asOf) {
			continue
		}
		everSessions += e.Sessions
		if e.OnDate.After(last) {
			last = e.OnDate
		}
		if e.OnDate.Before(from) {
			continue
		}
		sessions += e.Sessions
		attended += e.Attended
	}

	if sessions == 0 {
		s.Status = StatusNoData
		if everSessions == 0 {
			s.Observed = "no attendance data loaded for this student"
			s.Detail = []string{"Not one session has been recorded. This signal cannot say anything, and the absence of a flag here means nothing at all."}
		} else {
			s.Observed = "no attendance recorded in this window"
			s.Detail = []string{
				fmt.Sprintf("The last attendance record for this student is %s, which is outside the %s window.", last, plural(p.AttendanceWindowDays, "day", "days")),
				"Either the register has not been kept up, or the student has not been marked at all — and those are very different things, so the tool will not guess.",
			}
		}
		return s
	}

	s.Observed = fmt.Sprintf("%s over the last %s (%d of %d sessions)",
		percent(attended, sessions), plural(p.AttendanceWindowDays, "day", "days"), attended, sessions)
	s.Detail = []string{
		fmt.Sprintf("%d sessions held and %d attended between %s and %s. Floor set at %d%%.",
			sessions, attended, from, asOf, p.AttendanceFloorPct),
	}
	if everSessions > sessions {
		s.Detail = append(s.Detail, fmt.Sprintf("Older records exist outside this window (%d sessions in all) and are not counted here.", everSessions))
	}
	// Integer comparison: attended/sessions < floor/100, with no float anywhere.
	if attended*100 < p.AttendanceFloorPct*sessions {
		s.Status = StatusFired
	} else {
		s.Status = StatusClear
	}
	return s
}

// testSignal compares the average of the last K tests with the average of the K
// before them. Too few tests is no data, not a steady student.
func (r *Register) testSignal(entries []Entry, asOf Date) Signal {
	p := r.Params
	k := p.TestsPerSide
	s := Signal{
		Key:       "tests",
		Name:      "Test scores",
		Param:     "testDropPct",
		Threshold: fmt.Sprintf("fires at a %d%% or larger fall from the average of the previous %s to the average of the last %s", p.TestDropPct, plural(k, "test", "tests"), plural(k, "test", "tests")),
		Window:    fmt.Sprintf("the last %d tests on or before %s", 2*k, asOf),
	}

	type score struct {
		date Date
		seq  int
		name string
		bp   int // percentage in basis points, score*10000/maxScore
		raw  string
	}
	var scores []score
	for _, e := range entries {
		if e.Kind != KindTest || e.OnDate.After(asOf) || e.MaxScore < 1 {
			continue
		}
		scores = append(scores, score{
			date: e.OnDate, seq: e.Seq, name: e.TestName,
			bp:  e.Score * 10000 / e.MaxScore,
			raw: fmt.Sprintf("%s on %s: %d/%d (%s)", e.TestName, e.OnDate, e.Score, e.MaxScore, percent(e.Score, e.MaxScore)),
		})
	}
	sort.SliceStable(scores, func(i, j int) bool {
		if scores[i].date.Equal(scores[j].date) {
			return scores[i].seq < scores[j].seq
		}
		return scores[i].date.Before(scores[j].date)
	})

	if len(scores) < 2*k {
		s.Status = StatusNoData
		s.Observed = fmt.Sprintf("%s recorded; the trend needs %d", plural(len(scores), "test score", "test scores"), 2*k)
		s.Detail = []string{"A trend needs scores on both sides of it. This signal cannot say anything yet."}
		for _, sc := range scores {
			s.Detail = append(s.Detail, sc.raw)
		}
		return s
	}

	recent := scores[len(scores)-k:]
	earlier := scores[len(scores)-2*k : len(scores)-k]
	avg := func(in []score) int {
		total := 0
		for _, sc := range in {
			total += sc.bp
		}
		return total / len(in)
	}
	recentAvg, earlierAvg := avg(recent), avg(earlier)

	s.Detail = []string{
		fmt.Sprintf("Previous %s averaged %s; last %s averaged %s.",
			plural(k, "test", "tests"), bp(earlierAvg), plural(k, "test", "tests"), bp(recentAvg)),
	}
	for _, sc := range earlier {
		s.Detail = append(s.Detail, "earlier · "+sc.raw)
	}
	for _, sc := range recent {
		s.Detail = append(s.Detail, "recent · "+sc.raw)
	}

	if earlierAvg <= 0 {
		s.Status = StatusClear
		s.Observed = "the earlier average is nought, so there is no fall to measure"
		return s
	}
	fallBP := earlierAvg - recentAvg
	if fallBP <= 0 {
		s.Status = StatusClear
		s.Observed = fmt.Sprintf("no fall: %s then %s", bp(earlierAvg), bp(recentAvg))
		return s
	}
	// Relative fall in per cent, as integers: fall/earlier >= threshold/100.
	s.Observed = fmt.Sprintf("down %s, from %s to %s", relative(fallBP, earlierAvg), bp(earlierAvg), bp(recentAvg))
	if fallBP*100 >= p.TestDropPct*earlierAvg {
		s.Status = StatusFired
	} else {
		s.Status = StatusClear
	}
	return s
}

// ---------- formatting ----------

// Money renders an amount with the centre's symbol in front of it. The unit is
// spelled out wherever a reader could mistake it; the arithmetic never leaves
// minor units.
func (p Params) Money(m Minor) string { return p.Currency.Symbol + m.String() }

// percent renders a share to one decimal place using integer arithmetic only.
func percent(part, whole int) string {
	if whole == 0 {
		return "n/a"
	}
	tenths := part * 1000 / whole
	return fmt.Sprintf("%d.%d%%", tenths/10, abs(tenths%10))
}

// bp renders a percentage held in basis points to one decimal place.
func bp(v int) string {
	tenths := v / 10
	return fmt.Sprintf("%d.%d%%", tenths/10, abs(tenths%10))
}

// relative renders fall/base as a whole-number percentage, which is how the
// threshold is expressed.
func relative(fall, base int) string {
	if base == 0 {
		return "n/a"
	}
	return strconv.Itoa(fall*100/base) + "%"
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func labelOr(inst InstallmentStatus) string {
	if strings.TrimSpace(inst.Label) != "" {
		return inst.Label
	}
	return "Installment " + strconv.Itoa(inst.Index)
}
