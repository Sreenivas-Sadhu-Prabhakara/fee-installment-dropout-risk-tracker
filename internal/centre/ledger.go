package centre

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Kind is what an entry records. One append-only list carries all of them, in
// the order they were written, because the order is the record.
type Kind string

const (
	// KindPlan sets the installment schedule in force from its OnDate. A
	// reschedule mid-course is a new plan entry, not an edit of the old one.
	KindPlan Kind = "plan"
	// KindReceipt is money received from the student.
	KindReceipt Kind = "receipt"
	// KindRefund is money paid back, normally on withdrawal.
	KindRefund Kind = "refund"
	// KindAttendance is one record of sessions held against sessions attended.
	KindAttendance Kind = "attendance"
	// KindTest is one test score.
	KindTest Kind = "test"
	// KindWithdrawal records that the student left the course. Installments
	// falling due after that date stop being counted as owed.
	KindWithdrawal Kind = "withdrawal"
	// KindReminder records that this tool PREPARED a message. It never sent
	// one and cannot: the tool makes no outbound connection of any kind.
	KindReminder Kind = "reminder"
	// KindReminderSent records that the operator says they sent a prepared
	// message from their own phone. It is their assertion, marked as theirs.
	KindReminderSent Kind = "reminder-sent"
)

// AllKinds is every kind, for validation and for the interface.
func AllKinds() []Kind {
	return []Kind{KindPlan, KindReceipt, KindRefund, KindAttendance, KindTest,
		KindWithdrawal, KindReminder, KindReminderSent}
}

// ParseKind resolves a kind from a request.
func ParseKind(raw string) (Kind, error) {
	want := Kind(strings.ToLower(strings.TrimSpace(raw)))
	for _, k := range AllKinds() {
		if k == want {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not something this ledger records", raw)
}

// Installment is one scheduled payment in a fee plan.
type Installment struct {
	Label  string `json:"label"`
	DueOn  Date   `json:"dueOn"`
	Amount Minor  `json:"amount"`
}

// Student is who the ledger is about.
//
// Name, phone, attendance and test scores are personal data, and in a coaching
// centre they are frequently personal data about a minor. They stay in the one
// local file named by -data and go nowhere else. See the README for who can
// read that file.
type Student struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Course        string    `json:"course"`
	Batch         string    `json:"batch"`
	Phone         string    `json:"phone"`
	GuardianPhone string    `json:"guardianPhone"`
	EnrolledOn    Date      `json:"enrolledOn"`
	AddedAt       time.Time `json:"addedAt"`
}

// Entry is one append-only row of the register.
//
// Two dates sit side by side on purpose, and the interface labels both.
// RecordedAt is when this tool wrote the row, from the machine clock, and
// nothing can set it or change it. OnDate is the day the operator asserts the
// thing happened — the day the cash was handed over, the day the test was sat.
// A receipt written up a week late is a row recorded today for an event on a
// past date, and the ledger shows it as exactly that.
type Entry struct {
	ID         string    `json:"id"`
	StudentID  string    `json:"studentId"`
	Kind       Kind      `json:"kind"`
	Seq        int       `json:"seq"`
	RecordedAt time.Time `json:"recordedAt"`
	OnDate     Date      `json:"onDate"`
	Supersedes string    `json:"supersedes,omitempty"`
	Note       string    `json:"note,omitempty"`

	Installments []Installment `json:"installments,omitempty"`

	Amount    Minor  `json:"amount,omitempty"`
	Method    string `json:"method,omitempty"`
	ReceiptNo string `json:"receiptNo,omitempty"`

	Sessions int `json:"sessions,omitempty"`
	Attended int `json:"attended,omitempty"`

	TestName string `json:"testName,omitempty"`
	Score    int    `json:"score,omitempty"`
	MaxScore int    `json:"maxScore,omitempty"`

	Channel string `json:"channel,omitempty"`
	About   string `json:"about,omitempty"`
}

// Register is the whole local store: the centre's thresholds, its students and
// the one append-only list of entries.
//
// There is no edit path and no delete path anywhere in this package. A mistake
// is corrected by appending a correction that names the entry it supersedes,
// and both rows stay visible for ever. Balances are never stored: every total
// in this tool is replayed from these entries on demand.
type Register struct {
	Params   Params    `json:"params"`
	Students []Student `json:"students"`
	Entries  []Entry   `json:"entries"`
	NextSeq  int       `json:"nextSeq"`
}

// New starts an empty register with the default thresholds.
func New() *Register {
	return &Register{Params: DefaultParams(), Students: []Student{}, Entries: []Entry{}, NextSeq: 1}
}

// Normalise repairs a file written by an older build or edited by hand: sane
// thresholds, a sequence counter past every row, and entries in append order.
func (r *Register) Normalise() {
	r.Params = r.Params.Normalise()
	if r.Students == nil {
		r.Students = []Student{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	sort.SliceStable(r.Entries, func(i, j int) bool { return r.Entries[i].Seq < r.Entries[j].Seq })
	for _, e := range r.Entries {
		if e.Seq >= r.NextSeq {
			r.NextSeq = e.Seq + 1
		}
	}
	if r.NextSeq < 1 {
		r.NextSeq = 1
	}
}

// ---------- students ----------

// AddStudent puts a student on the register and returns the stored row with
// its generated id. The id is random rather than a name or a roll number, so
// that an id appearing in a URL or a log line says nothing about a child.
func (r *Register) AddStudent(in Student) (Student, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Course = strings.TrimSpace(in.Course)
	in.Batch = strings.TrimSpace(in.Batch)
	in.Phone = strings.TrimSpace(in.Phone)
	in.GuardianPhone = strings.TrimSpace(in.GuardianPhone)

	if in.Name == "" {
		return Student{}, errors.New("a student needs a name")
	}
	if len(in.Name) > 120 {
		return Student{}, errors.New("that name is too long for this register")
	}
	if err := checkPhone("student's phone", in.Phone); err != nil {
		return Student{}, err
	}
	if err := checkPhone("guardian's phone", in.GuardianPhone); err != nil {
		return Student{}, err
	}
	if !in.EnrolledOn.Zero() && in.EnrolledOn.After(Today()) {
		return Student{}, fmt.Errorf("the enrolment date %s is in the future", in.EnrolledOn)
	}

	id, err := newID("st")
	if err != nil {
		return Student{}, err
	}
	in.ID = id
	in.AddedAt = time.Now().UTC().Truncate(time.Second)
	r.Students = append(r.Students, in)
	return in, nil
}

// Student finds one student by id.
func (r *Register) Student(id string) (Student, bool) {
	for _, s := range r.Students {
		if s.ID == id {
			return s, true
		}
	}
	return Student{}, false
}

// ---------- entries ----------

// Append validates an entry and adds it to the end of the register. The id,
// the sequence number and the recording time are set here and are not taken
// from the caller, so no request can back-date a row.
func (r *Register) Append(in Entry) (Entry, error) {
	if _, ok := r.Student(in.StudentID); !ok {
		return Entry{}, errors.New("that student is not on this register")
	}
	kind, err := ParseKind(string(in.Kind))
	if err != nil {
		return Entry{}, err
	}
	in.Kind = kind
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		return Entry{}, errors.New("that note is too long; keep it under 500 characters")
	}

	if in.Supersedes != "" {
		if err := r.checkCorrection(in); err != nil {
			return Entry{}, err
		}
	}
	if err := r.validate(in); err != nil {
		return Entry{}, err
	}

	if kind == KindPlan {
		// Stored in due-date order so that every replay walks the schedule the
		// same way. The operator's own labels and amounts are untouched.
		sorted := append([]Installment(nil), in.Installments...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].DueOn.Before(sorted[j].DueOn) })
		in.Installments = sorted
	}

	id, err := newID("en")
	if err != nil {
		return Entry{}, err
	}
	in.ID = id
	in.Seq = r.NextSeq
	r.NextSeq++
	in.RecordedAt = time.Now().UTC().Truncate(time.Second)
	r.Entries = append(r.Entries, in)
	return in, nil
}

// checkCorrection enforces what a correction is allowed to be: a row of the
// same kind, about the same student, naming an entry that exists and has not
// already been superseded, with a reason written down.
func (r *Register) checkCorrection(in Entry) error {
	original, ok := r.Entry(in.Supersedes)
	if !ok {
		return fmt.Errorf("there is no entry %q to correct", in.Supersedes)
	}
	if original.StudentID != in.StudentID {
		return errors.New("a correction has to be about the same student as the entry it corrects")
	}
	if original.Kind != in.Kind {
		return fmt.Errorf("that entry is a %s; a correction has to be a %s too", original.Kind, original.Kind)
	}
	if r.IsSuperseded(original.ID) {
		return errors.New("that entry has already been corrected; correct the correction instead")
	}
	if in.Note == "" {
		return errors.New("a correction needs a note saying what was wrong with the original")
	}
	return nil
}

// validate checks the fields each kind actually uses.
func (r *Register) validate(in Entry) error {
	today := Today()
	needsPastDate := func(what string) error {
		if in.OnDate.Zero() {
			return fmt.Errorf("a %s needs the date it happened on", what)
		}
		if in.OnDate.After(today) {
			return fmt.Errorf("%s is in the future; a %s records something that has already happened", in.OnDate, what)
		}
		return nil
	}

	switch in.Kind {
	case KindPlan:
		if len(in.Installments) == 0 {
			return errors.New("a fee plan needs at least one installment")
		}
		if len(in.Installments) > 120 {
			return errors.New("that is more than 120 installments; this tool does not plan that far")
		}
		if in.OnDate.Zero() {
			return errors.New("a fee plan needs the date it takes effect from")
		}
		for i, inst := range in.Installments {
			if inst.DueOn.Zero() {
				return fmt.Errorf("installment %d has no due date", i+1)
			}
			if inst.Amount <= 0 {
				return fmt.Errorf("installment %d is %s; every installment has to be more than nothing", i+1, inst.Amount)
			}
			if len(inst.Label) > 80 {
				return fmt.Errorf("the label on installment %d is too long", i+1)
			}
		}
	case KindReceipt:
		if err := needsPastDate("receipt"); err != nil {
			return err
		}
		if in.Amount <= 0 {
			return errors.New("a receipt has to be for more than nothing")
		}
	case KindRefund:
		if err := needsPastDate("refund"); err != nil {
			return err
		}
		if in.Amount <= 0 {
			return errors.New("a refund has to be for more than nothing")
		}
		if in.Note == "" {
			return errors.New("a refund needs a note saying what it was for")
		}
	case KindAttendance:
		if err := needsPastDate("attendance record"); err != nil {
			return err
		}
		if in.Sessions < 1 {
			return errors.New("an attendance record covers at least one session")
		}
		if in.Sessions > 400 {
			return errors.New("that is more sessions than one record should cover; split it")
		}
		if in.Attended < 0 || in.Attended > in.Sessions {
			return fmt.Errorf("attended %d of %d sessions is not possible", in.Attended, in.Sessions)
		}
	case KindTest:
		if err := needsPastDate("test score"); err != nil {
			return err
		}
		if strings.TrimSpace(in.TestName) == "" {
			return errors.New("a test score needs the name of the test")
		}
		if in.MaxScore < 1 {
			return errors.New("a test needs a maximum score of at least one mark")
		}
		if in.Score < 0 || in.Score > in.MaxScore {
			return fmt.Errorf("a score of %d out of %d is not possible", in.Score, in.MaxScore)
		}
	case KindWithdrawal:
		if err := needsPastDate("withdrawal"); err != nil {
			return err
		}
	case KindReminder:
		if in.OnDate.Zero() {
			return errors.New("a prepared reminder needs today's date on it")
		}
		if _, err := ParseChannel(in.Channel); err != nil {
			return err
		}
	case KindReminderSent:
		if err := needsPastDate("sent mark"); err != nil {
			return err
		}
		about, ok := r.Entry(in.About)
		if !ok || about.Kind != KindReminder {
			return errors.New("a sent mark has to name the prepared reminder it is about")
		}
		if about.StudentID != in.StudentID {
			return errors.New("that prepared reminder is for a different student")
		}
	}
	return nil
}

// Entry finds one entry by id.
func (r *Register) Entry(id string) (Entry, bool) {
	for _, e := range r.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// IsSuperseded reports whether a later correction replaced this entry.
func (r *Register) IsSuperseded(id string) bool {
	for _, e := range r.Entries {
		if e.Supersedes == id {
			return true
		}
	}
	return false
}

// EntriesFor is every row about one student, superseded rows included, in
// append order. The interface shows them all and marks the superseded ones.
func (r *Register) EntriesFor(studentID string) []Entry {
	out := []Entry{}
	for _, e := range r.Entries {
		if e.StudentID == studentID {
			out = append(out, e)
		}
	}
	return out
}

// Live is every row about one student that has not been superseded. This is
// what every calculation in this tool replays.
func (r *Register) Live(studentID string) []Entry {
	out := []Entry{}
	for _, e := range r.Entries {
		if e.StudentID == studentID && !r.IsSuperseded(e.ID) {
			out = append(out, e)
		}
	}
	return out
}

// ---------- helpers ----------

// newID is a short random identifier. Random, not sequential and not derived
// from a name, so that an id in a URL reveals nothing about the student.
func newID(prefix string) (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("could not generate an identifier: %w", err)
	}
	return prefix + "-" + hex.EncodeToString(buf), nil
}

// checkPhone keeps obvious rubbish out of the field the reminder links are
// built from, without pretending to know what a valid number looks like in
// every district of two countries.
func checkPhone(what, raw string) error {
	if raw == "" {
		return nil
	}
	if len(raw) > 24 {
		return fmt.Errorf("the %s is too long to be a number", what)
	}
	digits := 0
	for _, c := range raw {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '+' || c == ' ' || c == '-' || c == '(' || c == ')':
		default:
			return fmt.Errorf("the %s has a %q in it; a number is digits, spaces, brackets, dashes and a leading +", what, string(c))
		}
	}
	if digits < 6 {
		return fmt.Errorf("the %s has only %d digits in it", what, digits)
	}
	return nil
}
