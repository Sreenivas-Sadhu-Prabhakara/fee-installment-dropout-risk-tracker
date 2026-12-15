package centre

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// Export file names. They carry no student name, no student id, no course and
// no date of birth — a file that lands in a downloads folder, an email
// attachment or a shared drive should not announce whose fees it is about.
const (
	LedgerFileName = "fee-ledger-export.csv"
	ReviewFileName = "retention-review-export.csv"
)

// WriteLedgerCSV writes every entry in the register in append order, superseded
// rows included and marked. It is the ledger, not a summary: a corrected row
// and its correction both appear, so the file can be read as the history it is.
//
// Money is written in both forms — the exact integer minor units the tool holds
// and the major-unit figure a person reads — because a spreadsheet that reopens
// the second one as a float must not be the only copy.
func WriteLedgerCSV(w io.Writer, r *Register) error {
	out := csv.NewWriter(w)
	cur := r.Params.Currency
	if err := out.Write([]string{"# " + NeverSends}); err != nil {
		return err
	}
	if err := out.Write([]string{
		"seq", "entry_id", "kind", "student_id", "student_name", "course", "batch",
		"recorded_at_utc", "event_date", "amount_" + cur.Minor, "amount_" + cur.Code,
		"receipt_no", "method", "sessions", "attended", "test_name", "score", "max_score",
		"channel", "about_entry", "supersedes", "superseded_by_later_entry", "installments", "note",
	}); err != nil {
		return err
	}
	for _, e := range r.Entries {
		student, _ := r.Student(e.StudentID)
		plan := ""
		for i, inst := range e.Installments {
			if i > 0 {
				plan += " | "
			}
			plan += fmt.Sprintf("%s due %s %s%s", inst.Label, inst.DueOn, cur.Symbol, inst.Amount)
		}
		if err := out.Write([]string{
			strconv.Itoa(e.Seq), e.ID, string(e.Kind), e.StudentID, student.Name, student.Course, student.Batch,
			e.RecordedAt.Format("2006-01-02T15:04:05Z"), e.OnDate.String(),
			strconv.FormatInt(int64(e.Amount), 10), e.Amount.String(),
			e.ReceiptNo, e.Method,
			intOrBlank(e.Sessions), intOrBlank(e.Sessions, e.Attended),
			e.TestName, intOrBlank(e.MaxScore, e.Score), intOrBlank(e.MaxScore),
			e.Channel, e.About, e.Supersedes, yesNo(r.IsSuperseded(e.ID)), plan, e.Note,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteReviewCSV writes one row per student with the fee position and every
// signal — its status, the threshold it was measured against and the values
// behind it. The threshold travels with the verdict, so a row read a month
// later still says why it says what it says.
func WriteReviewCSV(w io.Writer, r *Register, asOf Date) error {
	out := csv.NewWriter(w)
	cur := r.Params.Currency
	if err := out.Write([]string{"# " + Disclaimer}); err != nil {
		return err
	}
	header := []string{
		"student_id", "student_name", "course", "batch", "as_of",
		"flagged", "signals_fired", "flag_at_signals", "assessment_complete", "headline",
		"outstanding_" + cur.Code, "overdue_installments", "overdue_" + cur.Code, "oldest_due_on", "withdrawn_on",
	}
	for _, key := range []string{"fee", "attendance", "tests"} {
		header = append(header, key+"_status", key+"_threshold", key+"_observed")
	}
	if err := out.Write(header); err != nil {
		return err
	}

	for _, student := range r.Students {
		fee := r.FeeStateFor(student.ID, asOf)
		a := r.Assess(student.ID, asOf)
		row := []string{
			student.ID, student.Name, student.Course, student.Batch, a.AsOf.String(),
			yesNo(a.Flagged), strconv.Itoa(a.Fired), strconv.Itoa(a.FlagAtSignals), yesNo(a.Complete), a.Headline,
			fee.Outstanding.String(), strconv.Itoa(fee.OverdueCount), fee.OverdueAmount.String(),
			fee.OldestDueOn.String(), fee.WithdrawnOn.String(),
		}
		for _, s := range a.Signals {
			row = append(row, s.Status, s.Threshold, s.Observed)
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// intOrBlank writes a number only when the fields it belongs with are set, so
// that a receipt row does not claim nought sessions attended.
func intOrBlank(gate int, value ...int) string {
	if gate == 0 {
		return ""
	}
	if len(value) > 0 {
		return strconv.Itoa(value[0])
	}
	return strconv.Itoa(gate)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
