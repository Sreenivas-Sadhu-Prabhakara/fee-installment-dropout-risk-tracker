package centre

import (
	"errors"
	"strconv"
)

// InstallmentStatus is one scheduled payment with the part of the receipts
// that has reached it worked out by replay. Nothing here is stored.
type InstallmentStatus struct {
	Index     int    `json:"index"`
	Label     string `json:"label"`
	DueOn     Date   `json:"dueOn"`
	DueBy     Date   `json:"dueBy"` // DueOn plus the centre's grace days
	Amount    Minor  `json:"amount"`
	Allocated Minor  `json:"allocated"`
	Shortfall Minor  `json:"shortfall"`

	// Settled is paid, part or unpaid. Timing is cancelled, upcoming, due or
	// overdue. They are separate because they answer different questions: an
	// installment can be part-paid and not yet due.
	Settled     string `json:"settled"`
	Timing      string `json:"timing"`
	Overdue     bool   `json:"overdue"`
	DaysOverdue int    `json:"daysOverdue"`
}

// FeeState is the whole money position of one student on one day, derived by
// replaying the entries. It is never stored and never cached: every figure
// here is worked out from the ledger each time it is asked for, which is the
// only way a correction appended today can put a balance right.
type FeeState struct {
	AsOf Date `json:"asOf"`

	// HasPlan is false when no fee plan has taken effect by AsOf. The totals
	// are then all nought, and the interface says "no fee plan" rather than
	// showing a student who owes nothing.
	HasPlan           bool   `json:"hasPlan"`
	PlanRevisions     int    `json:"planRevisions"`
	PlanEntryID       string `json:"planEntryId"`
	PlanEffectiveFrom Date   `json:"planEffectiveFrom"`

	Installments []InstallmentStatus `json:"installments"`

	Scheduled   Minor `json:"scheduled"`   // the whole schedule in force
	Billed      Minor `json:"billed"`      // installments fallen due by AsOf, cancelled ones excluded
	Received    Minor `json:"received"`    // receipts dated on or before AsOf
	Refunded    Minor `json:"refunded"`    // refunds dated on or before AsOf
	NetReceived Minor `json:"netReceived"` // Received less Refunded
	Outstanding Minor `json:"outstanding"` // Billed less NetReceived, nought or more
	Credit      Minor `json:"credit"`      // paid ahead of the schedule, nought or more

	OverdueCount  int   `json:"overdueCount"`
	OverdueAmount Minor `json:"overdueAmount"`

	NextDue     *InstallmentStatus `json:"nextDue"`
	OldestDueOn Date               `json:"oldestDueOn"` // the oldest unpaid installment that has fallen due

	Withdrawn       bool  `json:"withdrawn"`
	WithdrawnOn     Date  `json:"withdrawnOn"`
	CancelledCount  int   `json:"cancelledCount"`
	CancelledAmount Minor `json:"cancelledAmount"`
}

// FeeStateFor replays one student's live entries into a money position.
//
// How a reschedule works: a plan entry restates the WHOLE schedule, not just
// the part of it still to come, and the plan in force on a day is the latest
// plan entry that had taken effect by then. So a course rescheduled in month
// three is three plan entries' worth of history in the ledger and exactly one
// schedule in force, and receipts already taken are allocated against the new
// schedule from the top.
//
// How receipts are allocated: oldest due date first, in whole minor units,
// until each installment is covered. A part payment leaves its installment
// short by the difference; a payment larger than the installment it lands on
// spills into the next one; anything past the end of the schedule is credit.
// A refund reduces the pool before allocation, so a refund on withdrawal
// un-allocates from the end of the schedule, which is where the money the
// centre is giving back actually sits.
func (r *Register) FeeStateFor(studentID string, asOf Date) FeeState {
	out := FeeState{AsOf: asOf, Installments: []InstallmentStatus{}}
	if asOf.Zero() {
		out.AsOf = Today()
		asOf = out.AsOf
	}
	entries := r.Live(studentID)

	// The withdrawal, if any, comes first: it decides which installments are
	// still owed at all.
	for _, e := range entries {
		if e.Kind == KindWithdrawal && !e.OnDate.After(asOf) {
			if !out.Withdrawn || e.OnDate.Before(out.WithdrawnOn) {
				out.Withdrawn, out.WithdrawnOn = true, e.OnDate
			}
		}
	}

	// The plan in force: the latest plan entry effective on or before asOf. A
	// later-dated plan is counted in PlanRevisions but changes nothing yet.
	var plan *Entry
	for i := range entries {
		e := entries[i]
		if e.Kind != KindPlan {
			continue
		}
		out.PlanRevisions++
		if e.OnDate.After(asOf) {
			continue
		}
		if plan == nil || !e.OnDate.Before(plan.OnDate) {
			plan = &entries[i]
		}
	}

	for _, e := range entries {
		if e.OnDate.After(asOf) {
			continue
		}
		switch e.Kind {
		case KindReceipt:
			out.Received += e.Amount
		case KindRefund:
			out.Refunded += e.Amount
		}
	}
	out.NetReceived = out.Received - out.Refunded

	if plan == nil {
		// No schedule in force. Money may still have changed hands, and the
		// interface shows it, but there is nothing to call outstanding.
		out.Credit = max0(out.NetReceived)
		return out
	}
	out.HasPlan = true
	out.PlanEntryID = plan.ID
	out.PlanEffectiveFrom = plan.OnDate

	pool := out.NetReceived
	for i, inst := range plan.Installments {
		status := InstallmentStatus{
			Index:  i + 1,
			Label:  inst.Label,
			DueOn:  inst.DueOn,
			DueBy:  AddDays(inst.DueOn, r.Params.GraceDays),
			Amount: inst.Amount,
		}
		out.Scheduled += inst.Amount

		// An installment falling due after the student withdrew is not owed.
		// It is shown, struck through, so the schedule still reads as the
		// schedule — but it is out of every total.
		if out.Withdrawn && inst.DueOn.After(out.WithdrawnOn) {
			status.Timing = "cancelled"
			status.Settled = "unpaid"
			out.CancelledCount++
			out.CancelledAmount += inst.Amount
			out.Installments = append(out.Installments, status)
			continue
		}

		if pool > 0 {
			take := pool
			if take > inst.Amount {
				take = inst.Amount
			}
			status.Allocated = take
			pool -= take
		}
		status.Shortfall = inst.Amount - status.Allocated

		switch {
		case status.Shortfall <= 0:
			status.Settled = "paid"
		case status.Allocated > 0:
			status.Settled = "part"
		default:
			status.Settled = "unpaid"
		}

		switch {
		case inst.DueOn.After(asOf):
			status.Timing = "upcoming"
		case asOf.After(status.DueBy):
			status.Timing = "overdue"
		default:
			status.Timing = "due"
		}

		if status.Timing != "upcoming" {
			out.Billed += inst.Amount
			if status.Shortfall > 0 && out.OldestDueOn.Zero() {
				out.OldestDueOn = inst.DueOn
			}
		}
		if status.Timing == "overdue" && status.Shortfall > 0 {
			// Days late belong to money still owed. An installment settled
			// after its date is paid, and calling it 101 days overdue on the
			// screen would be a small lie told in red.
			status.Overdue = true
			status.DaysOverdue = DaysBetween(status.DueBy, asOf)
			out.OverdueCount++
			out.OverdueAmount += status.Shortfall
		}
		if out.NextDue == nil && status.Shortfall > 0 && status.Timing != "cancelled" {
			next := status
			out.NextDue = &next
		}
		out.Installments = append(out.Installments, status)
	}

	out.Outstanding = max0(out.Billed - out.NetReceived)
	out.Credit = max0(pool)
	return out
}

func max0(m Minor) Minor {
	if m < 0 {
		return 0
	}
	return m
}

var (
	errNoFirstDue = errors.New("a fee plan needs the date the first installment is due")
	errBadGap     = errors.New("the gap between installments is a whole number of months, 0 to 24")
)

// BuildPlan lays out an even schedule from a total, a count, a first due date
// and a gap in months, applying RoundingRule to the remainder. It is a
// convenience for the form: the operator can change any figure afterwards,
// because what gets appended is whatever the form finally holds.
func BuildPlan(total Minor, count int, firstDueOn Date, everyMonths int) ([]Installment, error) {
	amounts, err := SplitEvenly(total, count)
	if err != nil {
		return nil, err
	}
	if firstDueOn.Zero() {
		return nil, errNoFirstDue
	}
	if everyMonths < 0 || everyMonths > 24 {
		return nil, errBadGap
	}
	out := make([]Installment, count)
	for i := range out {
		out[i] = Installment{
			Label:  ordinalLabel(i + 1),
			DueOn:  AddMonths(firstDueOn, i*everyMonths),
			Amount: amounts[i],
		}
	}
	return out, nil
}

func ordinalLabel(n int) string {
	switch n {
	case 1:
		return "Installment 1 (admission)"
	default:
		return "Installment " + strconv.Itoa(n)
	}
}
