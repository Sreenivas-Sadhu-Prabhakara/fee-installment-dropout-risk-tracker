package centre

import (
	"strings"
	"testing"
	"time"
)

func TestAddStudentValidation(t *testing.T) {
	cases := []struct {
		name string
		in   Student
		ok   bool
	}{
		{"a name is enough", Student{Name: "Asha K"}, true},
		{"an empty name", Student{Name: "   "}, false},
		{"an international number", Student{Name: "A", Phone: "+91 98765 43210"}, true},
		{"a Philippine number", Student{Name: "A", Phone: "0917 123 4567"}, true},
		{"a number with letters in it", Student{Name: "A", Phone: "98765ABCDE"}, false},
		{"a number too short to be one", Student{Name: "A", Phone: "12345"}, false},
		{"a guardian number that is rubbish", Student{Name: "A", GuardianPhone: "n/a"}, false},
		{"an enrolment date in the future", Student{Name: "A", EnrolledOn: AddDays(Today(), 1)}, false},
		{"an enrolment date in the past", Student{Name: "A", EnrolledOn: AddDays(Today(), -1)}, true},
		{"a name longer than the register takes", Student{Name: strings.Repeat("a", 121)}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := New()
			got, err := r.AddStudent(c.in)
			if c.ok {
				if err != nil {
					t.Fatalf("should be accepted: %v", err)
				}
				if !strings.HasPrefix(got.ID, "st-") || len(got.ID) != 19 {
					t.Errorf("id = %q, want a random st- identifier", got.ID)
				}
				if got.AddedAt.IsZero() {
					t.Error("AddedAt should be stamped by the tool")
				}
				return
			}
			if err == nil {
				t.Fatal("should be refused")
			}
			if len(r.Students) != 0 {
				t.Error("a refused student must not reach the register")
			}
		})
	}
}

func TestAppendValidation(t *testing.T) {
	cases := []struct {
		name  string
		entry func(id string) Entry
		ok    bool
	}{
		{"a plan with no installments", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindPlan, OnDate: day(0)}
		}, false},
		{"a plan with no effective date", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindPlan, Installments: []Installment{inst("1st", day(10), 100)}}
		}, false},
		{"a plan with a nought installment", func(id string) Entry {
			return plan(id, day(0), inst("1st", day(10), 0))
		}, false},
		{"a plan with an installment with no due date", func(id string) Entry {
			return plan(id, day(0), Installment{Label: "1st", Amount: 100})
		}, false},
		{"a plan dated into the future is allowed — a schedule is about the future", func(id string) Entry {
			return plan(id, day(30), inst("1st", day(60), 100000))
		}, true},
		{"a receipt dated tomorrow", func(id string) Entry {
			return receipt(id, day(1), 100000)
		}, false},
		{"a receipt for nothing", func(id string) Entry {
			return receipt(id, day(0), 0)
		}, false},
		{"a receipt with no date", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindReceipt, Amount: 100}
		}, false},
		{"a refund with no reason", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindRefund, OnDate: day(0), Amount: 100}
		}, false},
		{"a refund with a reason", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindRefund, OnDate: day(0), Amount: 100, Note: "withdrew"}
		}, true},
		{"attending more sessions than were held", func(id string) Entry {
			return attendance(id, day(0), 5, 6)
		}, false},
		{"attending none of five", func(id string) Entry {
			return attendance(id, day(0), 5, 0)
		}, true},
		{"an attendance record of no sessions", func(id string) Entry {
			return attendance(id, day(0), 0, 0)
		}, false},
		{"a test with no name", func(id string) Entry {
			return test(id, day(0), "  ", 10, 20)
		}, false},
		{"a test out of nothing", func(id string) Entry {
			return test(id, day(0), "Unit 1", 0, 0)
		}, false},
		{"a score above the maximum", func(id string) Entry {
			return test(id, day(0), "Unit 1", 21, 20)
		}, false},
		{"a nought score is a real score", func(id string) Entry {
			return test(id, day(0), "Unit 1", 0, 20)
		}, true},
		{"a withdrawal", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindWithdrawal, OnDate: day(-1)}
		}, true},
		{"a reminder on a channel that does not exist", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindReminder, OnDate: day(0), Channel: "pigeon"}
		}, false},
		{"a prepared reminder", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindReminder, OnDate: day(0), Channel: "whatsapp", Note: "fee-overdue"}
		}, true},
		{"a sent mark about nothing", func(id string) Entry {
			return Entry{StudentID: id, Kind: KindReminderSent, OnDate: day(0), About: "en-nope"}
		}, false},
		{"a kind this ledger does not record", func(id string) Entry {
			return Entry{StudentID: id, Kind: "promise", OnDate: day(0)}
		}, false},
		{"a note longer than the field takes", func(id string) Entry {
			e := receipt(id, day(0), 100)
			e.Note = strings.Repeat("x", 501)
			return e
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, id := fixture(t)
			before := len(r.Entries)
			_, err := r.Append(c.entry(id))
			if c.ok && err != nil {
				t.Fatalf("should be accepted: %v", err)
			}
			if !c.ok {
				if err == nil {
					t.Fatal("should be refused")
				}
				if len(r.Entries) != before {
					t.Error("a refused entry must not reach the ledger")
				}
			}
		})
	}
}

func TestAppendRefusesAnUnknownStudent(t *testing.T) {
	r := New()
	if _, err := r.Append(receipt("st-nobody", day(0), 1000)); err == nil {
		t.Error("an entry about a student who is not on the register should be refused")
	}
}

// TestAppendSetsItsOwnMetadata is the no-back-dating guarantee: whatever a
// caller puts in the id, sequence or recording time, the register overwrites it.
func TestAppendSetsItsOwnMetadata(t *testing.T) {
	r, id := fixture(t)
	forged := receipt(id, day(-3), 100000)
	forged.ID = "en-forged"
	forged.Seq = 999
	forged.RecordedAt = time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)

	saved, err := r.Append(forged)
	if err != nil {
		t.Fatalf("Append: %v", err)
	}
	if saved.ID == "en-forged" {
		t.Error("the caller's id was kept")
	}
	if saved.Seq != 1 {
		t.Errorf("seq = %d, want 1", saved.Seq)
	}
	if saved.RecordedAt.Year() < 2020 {
		t.Errorf("recordedAt = %s; the recording time is the machine's, never the caller's", saved.RecordedAt)
	}
	// The event date the operator asserted is kept, and it is a different
	// field from the recording time.
	if saved.OnDate != day(-3) {
		t.Errorf("onDate = %s, want the asserted date %s", saved.OnDate, day(-3))
	}

	second := mustAppend(t, r, receipt(id, day(-2), 100000))
	if second.Seq != 2 {
		t.Errorf("the second entry got seq %d", second.Seq)
	}
}

func TestCorrections(t *testing.T) {
	r, id := fixture(t)
	other, err := r.AddStudent(Student{Name: "Another Student"})
	if err != nil {
		t.Fatalf("AddStudent: %v", err)
	}
	original := mustAppend(t, r, receipt(id, day(-10), 100000))

	bad := []struct {
		name string
		in   Entry
	}{
		{"correcting an entry that does not exist", Entry{
			StudentID: id, Kind: KindReceipt, OnDate: day(-10), Amount: 1, Supersedes: "en-nope", Note: "x"}},
		{"correcting with a different kind", Entry{
			StudentID: id, Kind: KindRefund, OnDate: day(-10), Amount: 1, Supersedes: original.ID, Note: "x"}},
		{"correcting somebody else's entry", Entry{
			StudentID: other.ID, Kind: KindReceipt, OnDate: day(-10), Amount: 1, Supersedes: original.ID, Note: "x"}},
		{"correcting without saying what was wrong", Entry{
			StudentID: id, Kind: KindReceipt, OnDate: day(-10), Amount: 1, Supersedes: original.ID}},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			if _, err := r.Append(c.in); err == nil {
				t.Error("should be refused")
			}
		})
	}

	first := mustAppend(t, r, Entry{
		StudentID: id, Kind: KindReceipt, OnDate: day(-10), Amount: 200000,
		Supersedes: original.ID, Note: "the receipt book says 2,000",
	})
	if _, err := r.Append(Entry{
		StudentID: id, Kind: KindReceipt, OnDate: day(-10), Amount: 300000,
		Supersedes: original.ID, Note: "second go at the same row",
	}); err == nil {
		t.Error("an entry that has already been corrected should not be corrected twice; correct the correction")
	}

	// Correcting the correction is the supported path, and it chains.
	mustAppend(t, r, Entry{
		StudentID: id, Kind: KindReceipt, OnDate: day(-10), Amount: 250000,
		Supersedes: first.ID, Note: "and the bank statement says 2,500",
	})
	if len(r.EntriesFor(id)) != 3 {
		t.Errorf("the ledger holds %d rows for this student; all three must stay", len(r.EntriesFor(id)))
	}
	live := r.Live(id)
	if len(live) != 1 || live[0].Amount != 250000 {
		t.Errorf("live rows = %+v, want only the last correction", live)
	}
}

func TestNormaliseRepairsAHandEditedFile(t *testing.T) {
	r := &Register{}
	r.Normalise()
	if r.Students == nil || r.Entries == nil || r.NextSeq != 1 {
		t.Fatalf("an empty register should normalise: %+v", r)
	}
	if err := r.Params.Validate(); err != nil {
		t.Errorf("the thresholds should be valid after normalising: %v", err)
	}

	// Rows out of order, and a sequence counter behind them.
	student, _ := r.AddStudent(Student{Name: "A"})
	r.Entries = []Entry{
		{ID: "en-2", StudentID: student.ID, Kind: KindReceipt, Seq: 7, OnDate: day(-1), Amount: 100},
		{ID: "en-1", StudentID: student.ID, Kind: KindReceipt, Seq: 3, OnDate: day(-2), Amount: 100},
	}
	r.NextSeq = 1
	r.Normalise()
	if r.Entries[0].Seq != 3 || r.NextSeq != 8 {
		t.Errorf("after normalising: first seq %d, next %d, want 3 and 8", r.Entries[0].Seq, r.NextSeq)
	}
}

func TestParseKind(t *testing.T) {
	if _, err := ParseKind("RECEIPT"); err != nil {
		t.Errorf("a kind should be case-insensitive: %v", err)
	}
	if _, err := ParseKind("nonsense"); err == nil {
		t.Error("an unknown kind should be refused")
	}
}
