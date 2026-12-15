package centre

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var (
	errUnknownStudent = errors.New("that student is not on this register")
	errNoNumber       = errors.New("there is no phone number to build a link from")
)

// Channel is how a prepared message would be carried. The tool prepares it and
// builds a link. It does not carry it.
type Channel string

const (
	ChannelWhatsApp Channel = "whatsapp"
	ChannelSMS      Channel = "sms"
)

// ParseChannel resolves a channel from a request.
func ParseChannel(raw string) (Channel, error) {
	switch Channel(strings.ToLower(strings.TrimSpace(raw))) {
	case ChannelWhatsApp:
		return ChannelWhatsApp, nil
	case ChannelSMS:
		return ChannelSMS, nil
	}
	return "", fmt.Errorf("%q is not a channel: use whatsapp or sms", raw)
}

// NeverSends is the sentence the interface prints above every prepared
// message, and it is the literal truth about this binary: it opens no outbound
// connection, holds no gateway credential and has no code path that could send
// anything. The link opens WhatsApp or the messaging app on the operator's own
// phone or desktop, with the text filled in, and a human presses send.
const NeverSends = "This tool never sends a message. It writes the text and gives you a link; " +
	"you press send yourself, from your own phone or WhatsApp, and the message comes from your own number. " +
	"Nothing is marked sent unless you mark it sent."

// Template is one message this tool will draft.
type Template struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
	Needs   string `json:"needs"`
}

// Templates are deliberately few, and deliberately flat in tone.
//
// There is no "final notice", no warning about cancelled admission, no mention
// of the word default, and nothing a parent would be embarrassed to be shown.
// A fee reminder's job is to tell somebody a figure and a date and to make it
// easy to talk about; a tool that helps a centre lean on a family is a worse
// tool, not a more effective one. The drafts are editable before you send, and
// what you send is your own words in the end.
func Templates() []Template {
	return []Template{
		{"fee-due", "Next installment due", "States the next installment, its amount and its date.", "a fee plan"},
		{"fee-overdue", "Installment overdue", "States what is overdue and offers to re-plan the dates.", "a fee plan with something overdue"},
		{"attendance", "Missed classes", "Asks after a student who has not been in class. Mentions no money at all.", "nothing"},
		{"receipt", "Payment received, thank you", "Confirms the last payment and the position after it.", "a receipt"},
	}
}

// Recipient is who a message is addressed to.
type Recipient struct {
	Whom   string `json:"whom"` // "student" or "guardian"
	Number string `json:"number"`
}

// Prepared is a drafted message with the link that would carry it.
//
// Status is always "prepared". There is no "sent" here, because this tool
// cannot know: a sent mark is a separate entry the operator appends after they
// have actually sent it, and it is labelled as their assertion.
type Prepared struct {
	StudentID string    `json:"studentId"`
	Template  string    `json:"template"`
	Channel   Channel   `json:"channel"`
	To        Recipient `json:"to"`
	Text      string    `json:"text"`
	Link      string    `json:"link"`
	Status    string    `json:"status"`
	Notice    string    `json:"notice"`
	Problems  []string  `json:"problems"`
}

// PrepareReminder drafts a message for one student. Pass override to send the
// operator's own edited text through the same link builder, so that the link
// and the text can never drift apart.
//
// A missing phone number is reported in Problems and the link comes back empty.
// It is never quietly dropped: a reminder that cannot be delivered must not
// look like one that can.
func (r *Register) PrepareReminder(studentID, template string, channel Channel, whom, override string, asOf Date) (Prepared, error) {
	student, ok := r.Student(studentID)
	if !ok {
		return Prepared{}, errUnknownStudent
	}
	if asOf.Zero() {
		asOf = Today()
	}
	known := false
	for _, t := range Templates() {
		if t.Key == template {
			known = true
		}
	}
	if !known {
		return Prepared{}, fmt.Errorf("%q is not one of this tool's message drafts", template)
	}

	out := Prepared{
		StudentID: studentID,
		Template:  template,
		Channel:   channel,
		Status:    "prepared",
		Notice:    NeverSends,
		Problems:  []string{},
	}

	switch strings.ToLower(strings.TrimSpace(whom)) {
	case "":
		// Unasked, the guardian comes first and the student is the fallback.
		// Asked for by name, the answer is that number or nothing: quietly
		// sending a child's fee message to a different phone is not a fallback,
		// it is a disclosure.
		out.To = Recipient{Whom: "guardian", Number: student.GuardianPhone}
		if out.To.Number == "" {
			out.To = Recipient{Whom: "student", Number: student.Phone}
		}
	case "guardian":
		out.To = Recipient{Whom: "guardian", Number: student.GuardianPhone}
	case "student":
		out.To = Recipient{Whom: "student", Number: student.Phone}
	default:
		return Prepared{}, fmt.Errorf("%q is not a recipient: use student or guardian", whom)
	}

	if strings.TrimSpace(override) != "" {
		out.Text = strings.TrimSpace(override)
	} else {
		text, problems := r.draft(student, template, asOf)
		out.Text, out.Problems = text, problems
	}
	if len(out.Text) > 1200 {
		out.Text = out.Text[:1200]
		out.Problems = append(out.Problems, "the message was cut to 1200 characters")
	}

	if out.To.Number == "" {
		out.Problems = append(out.Problems,
			"no "+out.To.Whom+" phone number is on this student's record, so there is no link to open — add the number, or copy the text and send it yourself")
		return out, nil
	}
	link, err := MessageLink(channel, out.To.Number, r.Params.CountryCode, out.Text)
	if err != nil {
		out.Problems = append(out.Problems, err.Error())
		return out, nil
	}
	out.Link = link
	return out, nil
}

// draft writes the body of each template. Everything it states is taken from
// the replayed ledger, so a draft cannot quote a figure the register does not
// hold.
func (r *Register) draft(student Student, template string, asOf Date) (string, []string) {
	p := r.Params
	problems := []string{}
	centre := p.CentreName
	if centre == "" {
		centre = "your coaching centre"
		problems = append(problems, "the centre's name is not set under settings, so the draft says \"your coaching centre\"")
	}
	name := student.Name
	course := student.Course
	if course == "" {
		course = "the course"
	}
	fee := r.FeeStateFor(student.ID, asOf)

	switch template {
	case "fee-due":
		if !fee.HasPlan || fee.NextDue == nil {
			problems = append(problems, "there is no unpaid installment on this student's plan, so there is nothing to remind about")
			return "", problems
		}
		next := *fee.NextDue
		return fmt.Sprintf(
			"Namaste %s, this is a reminder from %s about the fees for %s.\n\n"+
				"%s: %s, due on %s.\n"+
				"Paid against it so far: %s.\n\n"+
				"If the date or the amount does not suit this month, please tell us and we will look at the plan together.",
			name, centre, course, labelOr(next), p.Money(next.Amount), next.DueOn, p.Money(next.Allocated)), problems

	case "fee-overdue":
		if !fee.HasPlan {
			problems = append(problems, "there is no fee plan on this student's record")
			return "", problems
		}
		if fee.OverdueCount == 0 {
			problems = append(problems, "nothing is overdue on this student's plan as of "+asOf.String())
			return "", problems
		}
		var lines strings.Builder
		for _, inst := range fee.Installments {
			if inst.Overdue {
				fmt.Fprintf(&lines, "  %s: %s, was due %s\n", labelOr(inst), p.Money(inst.Shortfall), inst.DueOn)
			}
		}
		return fmt.Sprintf(
			"Namaste %s, this is from %s about the fees for %s.\n\n"+
				"These installments are still open as of %s:\n%s\n"+
				"Total open: %s.\n\n"+
				"If paying all of it at once is difficult, please come and talk to us — we can spread it differently. "+
				"If you have already paid and we have missed the entry, please send us the receipt number and we will correct our register.",
			name, centre, course, asOf, lines.String(), p.Money(fee.OverdueAmount)), problems

	case "attendance":
		// No money in this one, by design.
		window := r.attendanceSignal(r.Live(student.ID), asOf)
		observed := window.Observed
		return fmt.Sprintf(
			"Namaste %s, this is from %s. We have missed you in %s recently (%s).\n\n"+
				"Is everything all right? If something has come up — at home, at work, with the timings — tell us and we will try to help. "+
				"If you would like the notes or an extra session for what you missed, just ask.",
			name, centre, course, observed), problems

	case "receipt":
		live := r.Live(student.ID)
		var last *Entry
		for i := range live {
			e := live[i]
			if e.Kind != KindReceipt || e.OnDate.After(asOf) {
				continue
			}
			if last == nil || !e.OnDate.Before(last.OnDate) {
				last = &live[i]
			}
		}
		if last == nil {
			problems = append(problems, "no receipt has been recorded for this student")
			return "", problems
		}
		tail := ""
		if fee.HasPlan {
			tail = fmt.Sprintf("\nAfter this, the position on %s is: %s outstanding.", asOf, p.Money(fee.Outstanding))
			if fee.NextDue != nil {
				tail += fmt.Sprintf("\nNext installment: %s on %s.", p.Money(fee.NextDue.Amount), fee.NextDue.DueOn)
			}
		}
		receiptNo := ""
		if last.ReceiptNo != "" {
			receiptNo = ", receipt no. " + last.ReceiptNo
		}
		return fmt.Sprintf(
			"Namaste %s, %s confirms receiving %s towards the fees for %s on %s%s. Thank you.%s",
			name, centre, p.Money(last.Amount), course, last.OnDate, receiptNo, tail), problems
	}
	return "", problems
}

// MessageLink builds the wa.me or sms: link that opens the operator's own app
// with the text already in it. It is the only place a link is built.
//
// WhatsApp needs a full international number with no plus and no punctuation.
// A number typed without a country code is completed with the centre's own
// dialling code, and the interface says which code it used — a wrong country
// code sends a stranger a message about somebody's child, so this is never
// guessed silently.
func MessageLink(channel Channel, number, countryCode, text string) (string, error) {
	digits := onlyDigits(number)
	if digits == "" {
		return "", errNoNumber
	}
	international := strings.HasPrefix(strings.TrimSpace(number), "+") || strings.HasPrefix(digits, "00")
	digits = strings.TrimPrefix(digits, "00")
	if !international && len(digits) <= 11 {
		cc := onlyDigits(countryCode)
		if cc == "" {
			return "", fmt.Errorf("%q has no country code and none is set under settings, so no link can be built", number)
		}
		digits = cc + strings.TrimPrefix(digits, "0")
	}
	if len(digits) < 8 || len(digits) > 15 {
		return "", fmt.Errorf("%q comes to %d digits with the country code, which is not a phone number", number, len(digits))
	}

	switch channel {
	case ChannelWhatsApp:
		return "https://wa.me/" + digits + "?text=" + escape(text), nil
	case ChannelSMS:
		// Some phones take ?body=, some &body=. This is the common form; if a
		// phone ignores it, the number is still right and the text is on the
		// screen to copy.
		return "sms:+" + digits + "?body=" + escape(text), nil
	}
	return "", fmt.Errorf("%q is not a channel", channel)
}

// escape percent-encodes the message. Spaces become %20 and not +, because the
// sms: scheme has no query string for + to mean a space in: a draft sent that
// way arrives with a plus between every word.
func escape(text string) string {
	return strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

func onlyDigits(raw string) string {
	var b strings.Builder
	for _, c := range raw {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}
