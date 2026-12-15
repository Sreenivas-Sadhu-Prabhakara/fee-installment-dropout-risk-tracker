package centre

import "testing"

// day is a date relative to this machine's today, so the fixtures stay in the
// past (which the ledger requires of an event date) whenever the tests are run.
func day(n int) Date { return AddDays(Today(), n) }

func fixture(t *testing.T) (*Register, string) {
	t.Helper()
	r := New()
	r.Params.CentreName = "Test Coaching Centre"
	student, err := r.AddStudent(Student{
		Name:          "A Student",
		Course:        "Class 10 Mathematics",
		Batch:         "Morning",
		Phone:         "+91 98765 43210",
		GuardianPhone: "9876500000",
		EnrolledOn:    day(-120),
	})
	if err != nil {
		t.Fatalf("AddStudent: %v", err)
	}
	return r, student.ID
}

func mustAppend(t *testing.T, r *Register, e Entry) Entry {
	t.Helper()
	saved, err := r.Append(e)
	if err != nil {
		t.Fatalf("Append(%s): %v", e.Kind, err)
	}
	return saved
}

func plan(id string, effective Date, installments ...Installment) Entry {
	return Entry{StudentID: id, Kind: KindPlan, OnDate: effective, Installments: installments}
}

func inst(label string, due Date, amount Minor) Installment {
	return Installment{Label: label, DueOn: due, Amount: amount}
}

func receipt(id string, on Date, amount Minor) Entry {
	return Entry{StudentID: id, Kind: KindReceipt, OnDate: on, Amount: amount, Method: "cash"}
}

// want holds the scalars each case asserts. A zero field is still asserted —
// "outstanding is nought" is exactly the claim worth pinning.
type want struct {
	hasPlan       bool
	planRevisions int
	scheduled     Minor
	billed        Minor
	received      Minor
	refunded      Minor
	outstanding   Minor
	credit        Minor
	overdueCount  int
	overdueAmount Minor
	withdrawn     bool
	cancelled     int
	cancelledAmt  Minor
}

func TestFeeStateReplay(t *testing.T) {
	cases := []struct {
		name    string
		grace   int
		setup   func(t *testing.T, r *Register, id string)
		asOf    Date
		want    want
		inspect func(t *testing.T, fee FeeState)
	}{
		{
			name: "a part payment leaves its installment short and still overdue",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-90),
					inst("1st", day(-60), 1000000),
					inst("2nd", day(-30), 1000000),
					inst("3rd", day(0), 1000000)))
				mustAppend(t, r, receipt(id, day(-55), 400000))
			},
			asOf: day(0),
			want: want{
				hasPlan: true, planRevisions: 1,
				scheduled: 3000000, billed: 3000000, received: 400000,
				outstanding: 2600000, overdueCount: 2, overdueAmount: 1600000,
			},
			inspect: func(t *testing.T, fee FeeState) {
				first := fee.Installments[0]
				if first.Settled != "part" || first.Allocated != 400000 || first.Shortfall != 600000 {
					t.Errorf("first installment = %+v, want part-paid 400000 of 1000000", first)
				}
				if !first.Overdue || first.DaysOverdue != 60 {
					t.Errorf("first installment should be 60 days overdue, got overdue=%v days=%d", first.Overdue, first.DaysOverdue)
				}
				// An installment due today is due, not overdue: the student
				// has the whole of the day to pay it.
				if third := fee.Installments[2]; third.Timing != "due" || third.Overdue {
					t.Errorf("the installment due today = %+v, want timing \"due\" and not overdue", third)
				}
			},
		},
		{
			name: "an early payment covers two installments and part of a third",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-10),
					inst("1st", day(0), 1000000),
					inst("2nd", day(30), 1000000),
					inst("3rd", day(60), 1000000)))
				mustAppend(t, r, receipt(id, day(0), 2500000))
			},
			asOf: day(0),
			want: want{
				hasPlan: true, planRevisions: 1,
				scheduled: 3000000, billed: 1000000, received: 2500000,
				outstanding: 0, credit: 0,
			},
			inspect: func(t *testing.T, fee FeeState) {
				if got := fee.Installments[1]; got.Settled != "paid" || got.Timing != "upcoming" {
					t.Errorf("the second installment = %+v, want paid and still upcoming", got)
				}
				if got := fee.Installments[2]; got.Allocated != 500000 || got.Settled != "part" {
					t.Errorf("the third installment = %+v, want 500000 allocated", got)
				}
				if fee.NextDue == nil || fee.NextDue.Index != 3 {
					t.Errorf("next due = %+v, want the third installment", fee.NextDue)
				}
			},
		},
		{
			name: "paying past the end of the schedule is credit, not a negative balance",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-10),
					inst("1st", day(0), 1000000),
					inst("2nd", day(30), 1000000)))
				mustAppend(t, r, receipt(id, day(0), 2500000))
			},
			asOf: day(0),
			want: want{
				hasPlan: true, planRevisions: 1,
				scheduled: 2000000, billed: 1000000, received: 2500000,
				outstanding: 0, credit: 500000,
			},
		},
		{
			name: "a plan rescheduled mid-course: the later revision is the one in force",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-90),
					inst("1st", day(-60), 1000000),
					inst("2nd", day(-30), 1000000),
					inst("3rd", day(0), 1000000)))
				mustAppend(t, r, receipt(id, day(-58), 1000000))
				mustAppend(t, r, plan(id, day(-20),
					inst("1st", day(-60), 1000000),
					inst("2nd re-planned", day(-10), 500000),
					inst("3rd re-planned", day(20), 750000),
					inst("4th re-planned", day(50), 750000)))
			},
			asOf: day(0),
			want: want{
				hasPlan: true, planRevisions: 2,
				scheduled: 3000000, billed: 1500000, received: 1000000,
				outstanding: 500000, overdueCount: 1, overdueAmount: 500000,
			},
			inspect: func(t *testing.T, fee FeeState) {
				if len(fee.Installments) != 4 {
					t.Fatalf("got %d installments, want the 4 of the revised plan", len(fee.Installments))
				}
				paid := fee.Installments[0]
				if paid.Settled != "paid" {
					t.Error("the receipt taken under the old plan should still cover the first installment of the new one")
				}
				// It was settled long after its date, and it still carries no
				// days-late figure: days late belong to money still owed, and
				// calling a paid installment 60 days overdue on the screen
				// would be a small lie told in red.
				if paid.Timing != "overdue" || paid.Overdue || paid.DaysOverdue != 0 {
					t.Errorf("a settled installment past its date = %+v", paid)
				}
			},
		},
		{
			name: "before the reschedule took effect, the earlier plan is the one in force",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-90),
					inst("1st", day(-60), 1000000),
					inst("2nd", day(-30), 1000000),
					inst("3rd", day(0), 1000000)))
				mustAppend(t, r, receipt(id, day(-58), 1000000))
				mustAppend(t, r, plan(id, day(-20),
					inst("1st", day(-60), 1000000),
					inst("2nd re-planned", day(-10), 500000)))
			},
			asOf: day(-25),
			want: want{
				hasPlan: true, planRevisions: 2,
				scheduled: 3000000, billed: 2000000, received: 1000000,
				outstanding: 1000000, overdueCount: 1, overdueAmount: 1000000,
			},
			inspect: func(t *testing.T, fee FeeState) {
				if len(fee.Installments) != 3 {
					t.Fatalf("got %d installments, want the 3 of the plan in force on that day", len(fee.Installments))
				}
			},
		},
		{
			name: "a refund on withdrawal cancels the installments that had not fallen due",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-90),
					inst("1st", day(-60), 500000),
					inst("2nd", day(-30), 500000),
					inst("3rd", day(0), 500000),
					inst("4th", day(30), 500000)))
				mustAppend(t, r, receipt(id, day(-55), 1500000))
				mustAppend(t, r, Entry{StudentID: id, Kind: KindWithdrawal, OnDate: day(-5), Note: "moved city"})
				mustAppend(t, r, Entry{StudentID: id, Kind: KindRefund, OnDate: day(-2), Amount: 500000, Note: "unused third installment returned"})
			},
			asOf: day(0),
			want: want{
				hasPlan: true, planRevisions: 1,
				scheduled: 2000000, billed: 1000000, received: 1500000, refunded: 500000,
				outstanding: 0, credit: 0,
				withdrawn: true, cancelled: 2, cancelledAmt: 1000000,
			},
			inspect: func(t *testing.T, fee FeeState) {
				if fee.Installments[2].Timing != "cancelled" || fee.Installments[3].Timing != "cancelled" {
					t.Error("the installments falling due after the withdrawal should be cancelled, not owed")
				}
				if fee.NetReceived != 1000000 {
					t.Errorf("net received = %d, want 1000000", fee.NetReceived)
				}
			},
		},
		{
			name: "a refund larger than the unused part leaves the student owing again",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-90),
					inst("1st", day(-60), 500000),
					inst("2nd", day(-30), 500000),
					inst("3rd", day(30), 500000)))
				mustAppend(t, r, receipt(id, day(-55), 1500000))
				mustAppend(t, r, Entry{StudentID: id, Kind: KindWithdrawal, OnDate: day(-5), Note: "left"})
				mustAppend(t, r, Entry{StudentID: id, Kind: KindRefund, OnDate: day(-2), Amount: 800000, Note: "refunded more than the unused part"})
			},
			asOf: day(0),
			want: want{
				hasPlan: true, planRevisions: 1,
				scheduled: 1500000, billed: 1000000, received: 1500000, refunded: 800000,
				outstanding: 300000, overdueCount: 1, overdueAmount: 300000,
				withdrawn: true, cancelled: 1, cancelledAmt: 500000,
			},
		},
		{
			name:  "a grace period moves the overdue boundary and nothing else",
			grace: 5,
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(-90),
					inst("inside the grace period", day(-3), 100000),
					inst("past it", day(-10), 100000)))
			},
			asOf: day(0),
			want: want{
				hasPlan: true, planRevisions: 1,
				scheduled: 200000, billed: 200000, outstanding: 200000,
				overdueCount: 1, overdueAmount: 100000,
			},
			inspect: func(t *testing.T, fee FeeState) {
				// Stored in due-date order, so the older one comes first.
				if got := fee.Installments[0]; got.DaysOverdue != 5 || !got.Overdue {
					t.Errorf("the installment due 10 days ago with 5 grace days = %+v, want 5 days overdue", got)
				}
				if got := fee.Installments[1]; got.Timing != "due" || got.Overdue {
					t.Errorf("the installment inside the grace period = %+v, want timing \"due\"", got)
				}
			},
		},
		{
			name: "no fee plan is not a student who owes nothing",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, receipt(id, day(-5), 250000))
			},
			asOf: day(0),
			want: want{hasPlan: false, received: 250000, credit: 250000},
			inspect: func(t *testing.T, fee FeeState) {
				if len(fee.Installments) != 0 {
					t.Error("there is no schedule, so there are no installments to show")
				}
			},
		},
		{
			name: "a plan dated into the future is not yet in force",
			setup: func(t *testing.T, r *Register, id string) {
				mustAppend(t, r, plan(id, day(30), inst("1st", day(30), 500000)))
			},
			asOf: day(0),
			want: want{hasPlan: false, planRevisions: 1},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, id := fixture(t)
			r.Params.GraceDays = c.grace
			c.setup(t, r, id)
			fee := r.FeeStateFor(id, c.asOf)

			checks := []struct {
				what string
				got  any
				want any
			}{
				{"hasPlan", fee.HasPlan, c.want.hasPlan},
				{"planRevisions", fee.PlanRevisions, c.want.planRevisions},
				{"scheduled", fee.Scheduled, c.want.scheduled},
				{"billed", fee.Billed, c.want.billed},
				{"received", fee.Received, c.want.received},
				{"refunded", fee.Refunded, c.want.refunded},
				{"outstanding", fee.Outstanding, c.want.outstanding},
				{"credit", fee.Credit, c.want.credit},
				{"overdueCount", fee.OverdueCount, c.want.overdueCount},
				{"overdueAmount", fee.OverdueAmount, c.want.overdueAmount},
				{"withdrawn", fee.Withdrawn, c.want.withdrawn},
				{"cancelledCount", fee.CancelledCount, c.want.cancelled},
				{"cancelledAmount", fee.CancelledAmount, c.want.cancelledAmt},
			}
			for _, check := range checks {
				if check.got != check.want {
					t.Errorf("%s = %v, want %v", check.what, check.got, check.want)
				}
			}
			if c.inspect != nil {
				c.inspect(t, fee)
			}
		})
	}
}

// TestFeeStateIsDerivedNotStored is the trap-4 guarantee in a test: appending a
// correction changes every total, because no total was ever stored.
func TestFeeStateIsDerivedNotStored(t *testing.T) {
	r, id := fixture(t)
	mustAppend(t, r, plan(id, day(-90), inst("1st", day(-60), 1000000)))
	wrong := mustAppend(t, r, receipt(id, day(-55), 100000)) // typed ₹1,000 instead of ₹10,000

	if got := r.FeeStateFor(id, day(0)).Outstanding; got != 900000 {
		t.Fatalf("outstanding before the correction = %d, want 900000", got)
	}

	corrected := Entry{
		StudentID: id, Kind: KindReceipt, OnDate: day(-55), Amount: 1000000,
		Method: "cash", Supersedes: wrong.ID, Note: "typed 1,000 instead of 10,000",
	}
	mustAppend(t, r, corrected)

	fee := r.FeeStateFor(id, day(0))
	if fee.Outstanding != 0 || fee.Received != 1000000 {
		t.Errorf("after the correction: outstanding %d received %d, want 0 and 1000000", fee.Outstanding, fee.Received)
	}
	if len(r.EntriesFor(id)) != 3 {
		t.Errorf("the ledger holds %d rows; the wrong receipt must still be there", len(r.EntriesFor(id)))
	}
	if !r.IsSuperseded(wrong.ID) {
		t.Error("the original receipt should be marked superseded")
	}
}

func TestBuildPlanUsesTheRoundingRule(t *testing.T) {
	got, err := BuildPlan(2450000, 3, MustParseDate("2026-07-05"), 1)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	wantAmounts := []Minor{816668, 816666, 816666}
	wantDues := []string{"2026-07-05", "2026-08-05", "2026-09-05"}
	for i := range got {
		if got[i].Amount != wantAmounts[i] {
			t.Errorf("installment %d = %d, want %d", i+1, got[i].Amount, wantAmounts[i])
		}
		if got[i].DueOn.String() != wantDues[i] {
			t.Errorf("installment %d due %s, want %s", i+1, got[i].DueOn, wantDues[i])
		}
	}
	if sum := Sum(got[0].Amount, got[1].Amount, got[2].Amount); sum != 2450000 {
		t.Errorf("the built plan sums to %d, not 2450000", sum)
	}
}

func TestBuildPlanClampsToMonthEnd(t *testing.T) {
	got, err := BuildPlan(300000, 3, MustParseDate("2026-12-31"), 1)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	// 31 January plus a month is the end of February, not the 3rd of March.
	if got[2].DueOn.String() != "2027-02-28" {
		t.Errorf("third due %s, want 2027-02-28", got[2].DueOn)
	}
}

func TestBuildPlanRefusesNonsense(t *testing.T) {
	if _, err := BuildPlan(100000, 2, Date{}, 1); err == nil {
		t.Error("a plan with no first due date should be refused")
	}
	if _, err := BuildPlan(100000, 2, Today(), 99); err == nil {
		t.Error("a 99-month gap should be refused")
	}
}
