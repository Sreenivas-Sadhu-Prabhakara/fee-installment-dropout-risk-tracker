package centre

import (
	"encoding/csv"
	"strings"
	"testing"
)

func readCSV(t *testing.T, raw string) [][]string {
	t.Helper()
	reader := csv.NewReader(strings.NewReader(raw))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("the export does not parse as CSV: %v", err)
	}
	return rows
}

func TestWriteLedgerCSV(t *testing.T) {
	r, id := fixture(t)
	mustAppend(t, r, plan(id, day(-90), inst("1st", day(-60), 816668), inst("2nd", day(-30), 816666)))
	wrong := mustAppend(t, r, receipt(id, day(-55), 100000))
	mustAppend(t, r, Entry{StudentID: id, Kind: KindReceipt, OnDate: day(-55), Amount: 816668,
		Method: "cash", Supersedes: wrong.ID, Note: "receipt book says 8,166.68"})
	mustAppend(t, r, attendance(id, day(-5), 10, 4))

	var out strings.Builder
	if err := WriteLedgerCSV(&out, r); err != nil {
		t.Fatalf("WriteLedgerCSV: %v", err)
	}
	rows := readCSV(t, out.String())

	if !strings.HasPrefix(rows[0][0], "# ") || !strings.Contains(rows[0][0], "never sends") {
		t.Errorf("the first row should carry the notice, got %q", rows[0][0])
	}
	header := rows[1]
	if header[0] != "seq" || header[9] != "amount_paise" || header[10] != "amount_INR" {
		t.Errorf("header = %v", header)
	}
	if len(rows) != 2+len(r.Entries) {
		t.Fatalf("got %d rows for %d entries", len(rows), len(r.Entries))
	}

	index := map[string]int{}
	for i, name := range header {
		index[name] = i
	}
	// The superseded receipt is still in the file, and marked.
	superseded := rows[3]
	if superseded[index["kind"]] != "receipt" || superseded[index["superseded_by_later_entry"]] != "yes" {
		t.Errorf("the corrected receipt row = %v", superseded)
	}
	correction := rows[4]
	if correction[index["supersedes"]] != wrong.ID {
		t.Errorf("the correction does not name what it replaced: %v", correction)
	}
	// Money goes out in both forms, and the exact one is the integer.
	if correction[index["amount_paise"]] != "816668" || correction[index["amount_INR"]] != "8166.68" {
		t.Errorf("amounts = %q and %q", correction[index["amount_paise"]], correction[index["amount_INR"]])
	}
	// A receipt row must not claim nought sessions attended.
	if correction[index["sessions"]] != "" || correction[index["attended"]] != "" {
		t.Errorf("a receipt row should leave the attendance columns empty: %v", correction)
	}
	att := rows[5]
	if att[index["sessions"]] != "10" || att[index["attended"]] != "4" {
		t.Errorf("the attendance row = %v", att)
	}
	// The plan row carries the schedule in a readable form.
	if !strings.Contains(rows[2][index["installments"]], "1st due "+day(-60).String()+" ₹8166.68") {
		t.Errorf("the plan row = %q", rows[2][index["installments"]])
	}
}

func TestWriteReviewCSVCarriesTheThresholdWithTheVerdict(t *testing.T) {
	r, id := fixture(t)
	mustAppend(t, r, plan(id, day(-120),
		inst("1st", day(-90), 500000), inst("2nd", day(-60), 500000), inst("3rd", day(-30), 500000)))
	mustAppend(t, r, attendance(id, day(-5), 10, 4))
	// A second student with nothing recorded at all.
	quiet, err := r.AddStudent(Student{Name: "Quiet Student"})
	if err != nil {
		t.Fatalf("AddStudent: %v", err)
	}

	var out strings.Builder
	if err := WriteReviewCSV(&out, r, day(0)); err != nil {
		t.Fatalf("WriteReviewCSV: %v", err)
	}
	rows := readCSV(t, out.String())

	if !strings.Contains(rows[0][0], "not a prediction") {
		t.Errorf("the review export must carry the disclaimer, got %q", rows[0][0])
	}
	index := map[string]int{}
	for i, name := range rows[1] {
		index[name] = i
	}
	for _, column := range []string{"fee_status", "fee_threshold", "fee_observed",
		"attendance_status", "attendance_threshold", "tests_observed", "assessment_complete"} {
		if _, ok := index[column]; !ok {
			t.Errorf("the review export has no %s column", column)
		}
	}

	flagged, silent := rows[2], rows[3]
	if flagged[index["student_id"]] != id {
		flagged, silent = silent, flagged
	}
	if flagged[index["flagged"]] != "yes" || flagged[index["fee_status"]] != StatusFired {
		t.Errorf("the student with three overdue installments = %v", flagged)
	}
	// Flagged on two signals, and still incomplete because nobody has
	// recorded a test. Both facts go out in the same row.
	if flagged[index["assessment_complete"]] != "no" || flagged[index["tests_status"]] != StatusNoData {
		t.Errorf("a flagged row with a missing signal must say so: %v", flagged)
	}
	if flagged[index["overdue_installments"]] != "3" || flagged[index["overdue_INR"]] != "15000.00" {
		t.Errorf("overdue columns = %q %q", flagged[index["overdue_installments"]], flagged[index["overdue_INR"]])
	}
	if !strings.Contains(flagged[index["fee_threshold"]], "fires at 2 installments overdue") {
		t.Errorf("the threshold did not travel with the verdict: %q", flagged[index["fee_threshold"]])
	}
	// The student nobody has recorded anything about is not a clean row.
	if silent[index["student_id"]] != quiet.ID {
		t.Fatalf("the second row is not the quiet student: %v", silent)
	}
	if silent[index["assessment_complete"]] != "no" || silent[index["fee_status"]] != StatusNoData {
		t.Errorf("a student with no data should export as incomplete, got %v", silent)
	}
	if !strings.Contains(silent[index["headline"]], "no data here at all") {
		t.Errorf("headline = %q", silent[index["headline"]])
	}
}

// TestExportFileNamesCarryNoIdentifier is trap 9: a file that lands in a
// downloads folder must not announce whose fees it is about.
func TestExportFileNamesCarryNoIdentifier(t *testing.T) {
	for _, name := range []string{LedgerFileName, ReviewFileName} {
		for _, bad := range []string{"student", "name", "phone", "id"} {
			if strings.Contains(name, bad) {
				t.Errorf("the export file name %q contains %q", name, bad)
			}
		}
		if !strings.HasSuffix(name, ".csv") {
			t.Errorf("%q should be a .csv", name)
		}
	}
}
