package centre

import (
	"net/url"
	"strings"
	"testing"
)

func TestMessageLink(t *testing.T) {
	cases := []struct {
		name    string
		channel Channel
		number  string
		cc      string
		want    string
		wantErr bool
	}{
		{"an international number keeps its own code", ChannelWhatsApp, "+91 98765 43210", "63",
			"https://wa.me/919876543210?text=hello", false},
		{"a local Indian number takes the centre's code", ChannelWhatsApp, "98765 43210", "91",
			"https://wa.me/919876543210?text=hello", false},
		{"a leading nought is dropped when the code goes on", ChannelWhatsApp, "0917 123 4567", "63",
			"https://wa.me/639171234567?text=hello", false},
		{"a 00 prefix is an international number", ChannelWhatsApp, "0063 917 123 4567", "91",
			"https://wa.me/639171234567?text=hello", false},
		{"sms gets the plus back", ChannelSMS, "+91 98765 43210", "91",
			"sms:+919876543210?body=hello", false},
		{"a number with no digits", ChannelWhatsApp, "n/a", "91", "", true},
		{"a number too short even with a code", ChannelWhatsApp, "12345", "91", "", false},
		{"no country code and a local number", ChannelWhatsApp, "9876543210", "", "", true},
		{"a channel that does not exist", Channel("pigeon"), "+919876543210", "91", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := MessageLink(c.channel, c.number, c.cc, "hello")
			if c.wantErr {
				if err == nil {
					t.Fatalf("want an error, got %q", got)
				}
				return
			}
			if c.want == "" {
				// A number that cannot make a link must produce an error, not
				// a link to somebody else.
				if err == nil {
					t.Fatalf("want an error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("MessageLink: %v", err)
			}
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestMessageLinkEncodesSpacesAsPercentTwenty: a plus means a space in a query
// string and a literal plus in an sms: URI, so every space goes out as %20.
func TestMessageLinkEncodesSpacesAsPercentTwenty(t *testing.T) {
	for _, channel := range []Channel{ChannelWhatsApp, ChannelSMS} {
		got, err := MessageLink(channel, "+919876543210", "91", "two words")
		if err != nil {
			t.Fatalf("MessageLink: %v", err)
		}
		if strings.Contains(got, "+") && strings.Contains(strings.SplitN(got, "=", 2)[1], "+") {
			t.Errorf("%s link carries a + where a space belongs: %q", channel, got)
		}
		if !strings.Contains(got, "two%20words") {
			t.Errorf("%s link = %q, want the space as %%20", channel, got)
		}
	}
}

func TestMessageLinkEscapesTheText(t *testing.T) {
	text := "Due 2026-07-05: ₹8,166.68 & nothing else"
	got, err := MessageLink(ChannelWhatsApp, "+919876543210", "91", text)
	if err != nil {
		t.Fatalf("MessageLink: %v", err)
	}
	if strings.Contains(got, "&") && !strings.Contains(got, "%26") {
		t.Errorf("an ampersand in the text would split the query: %q", got)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatalf("the link does not parse: %v", err)
	}
	if parsed.Query().Get("text") != text {
		t.Errorf("the text came back as %q", parsed.Query().Get("text"))
	}
}

func readyStudent(t *testing.T) (*Register, string) {
	t.Helper()
	r, id := fixture(t)
	mustAppend(t, r, plan(id, day(-120),
		inst("1st", day(-90), 500000),
		inst("2nd", day(-60), 500000),
		inst("3rd", day(30), 500000)))
	mustAppend(t, r, receipt(id, day(-88), 500000))
	mustAppend(t, r, attendance(id, day(-5), 10, 5))
	return r, id
}

func TestPrepareReminder(t *testing.T) {
	r, id := readyStudent(t)

	cases := []struct {
		name     string
		template string
		whom     string
		wantText []string
		wantNo   []string
		wantProb bool
	}{
		{
			name:     "the overdue draft states the figure, the date and an offer to re-plan",
			template: "fee-overdue", whom: "guardian",
			wantText: []string{"A Student", "Test Coaching Centre", "₹5000.00", day(-60).String(), "spread it differently", "correct our register"},
			// Nothing that leans on a family.
			wantNo: []string{"final notice", "defaulter", "legal", "cancel", "immediately"},
		},
		{
			name: "the next-installment draft states the next one only",
			// The next installment to pay is the oldest unpaid one, which here
			// is already past its date. The draft states that one, flatly,
			// without the word overdue anywhere in it.
			template: "fee-due", whom: "student",
			wantText: []string{"2nd", "₹5000.00", day(-60).String(), "does not suit"},
			wantNo:   []string{"overdue", "final"},
		},
		{
			name:     "the attendance draft mentions no money at all",
			template: "attendance", whom: "guardian",
			wantText: []string{"missed you", "50.0%", "Is everything all right?"},
			wantNo:   []string{"₹", "fee", "installment", "pay"},
		},
		{
			name:     "the receipt draft confirms what came in",
			template: "receipt", whom: "guardian",
			wantText: []string{"confirms receiving ₹5000.00", "Thank you", "outstanding"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := r.PrepareReminder(id, c.template, ChannelWhatsApp, c.whom, "", day(0))
			if err != nil {
				t.Fatalf("PrepareReminder: %v", err)
			}
			if got.Status != "prepared" {
				t.Errorf("status = %q; this tool can only ever prepare", got.Status)
			}
			if !strings.Contains(got.Notice, "never sends") {
				t.Errorf("notice = %q", got.Notice)
			}
			if got.Link == "" {
				t.Error("there is a number on this student, so there should be a link")
			}
			lower := strings.ToLower(got.Text)
			for _, fragment := range c.wantText {
				if !strings.Contains(got.Text, fragment) {
					t.Errorf("the draft does not contain %q:\n%s", fragment, got.Text)
				}
			}
			for _, fragment := range c.wantNo {
				if strings.Contains(lower, strings.ToLower(fragment)) {
					t.Errorf("the draft should not contain %q:\n%s", fragment, got.Text)
				}
			}
			if len(got.Problems) != 0 && !c.wantProb {
				t.Errorf("problems = %v", got.Problems)
			}
		})
	}
}

func TestPrepareReminderAddressesTheGuardianByDefault(t *testing.T) {
	r, id := readyStudent(t)
	got, err := r.PrepareReminder(id, "fee-overdue", ChannelWhatsApp, "", "", day(0))
	if err != nil {
		t.Fatalf("PrepareReminder: %v", err)
	}
	if got.To.Whom != "guardian" || !strings.Contains(got.Link, "919876500000") {
		t.Errorf("to = %+v, link = %q, want the guardian's number", got.To, got.Link)
	}
}

// TestPrepareReminderWithNoNumberSaysSoLoudly is trap 11 applied to messaging:
// a reminder that cannot be delivered must not look like one that can.
func TestPrepareReminderWithNoNumberSaysSoLoudly(t *testing.T) {
	r := New()
	r.Params.CentreName = "Test Centre"
	student, err := r.AddStudent(Student{Name: "No Phone", Course: "Spoken English"})
	if err != nil {
		t.Fatalf("AddStudent: %v", err)
	}
	mustAppend(t, r, plan(student.ID, day(-60), inst("1st", day(-30), 100000)))

	got, err := r.PrepareReminder(student.ID, "fee-overdue", ChannelWhatsApp, "guardian", "", day(0))
	if err != nil {
		t.Fatalf("PrepareReminder: %v", err)
	}
	if got.Link != "" {
		t.Error("there is no number, so there must be no link")
	}
	if len(got.Problems) == 0 || !strings.Contains(strings.Join(got.Problems, " "), "no guardian phone number") {
		t.Errorf("problems = %v, want the missing number named", got.Problems)
	}
	if got.Text == "" {
		t.Error("the text should still be drafted so it can be copied by hand")
	}
}

func TestPrepareReminderRefusesToInventFacts(t *testing.T) {
	r, id := fixture(t) // no plan, no receipts, no attendance
	for _, template := range []string{"fee-due", "fee-overdue", "receipt"} {
		got, err := r.PrepareReminder(id, template, ChannelWhatsApp, "guardian", "", day(0))
		if err != nil {
			t.Fatalf("PrepareReminder(%s): %v", template, err)
		}
		if got.Text != "" {
			t.Errorf("%s drafted a message with nothing to draft from:\n%s", template, got.Text)
		}
		if len(got.Problems) == 0 {
			t.Errorf("%s should say why there is nothing to send", template)
		}
	}
}

func TestPrepareReminderUsesTheOperatorsOwnWords(t *testing.T) {
	r, id := readyStudent(t)
	got, err := r.PrepareReminder(id, "fee-overdue", ChannelWhatsApp, "guardian", "My own words, with an & in them", day(0))
	if err != nil {
		t.Fatalf("PrepareReminder: %v", err)
	}
	if got.Text != "My own words, with an & in them" {
		t.Errorf("text = %q", got.Text)
	}
	parsed, _ := url.Parse(got.Link)
	if parsed.Query().Get("text") != got.Text {
		t.Error("the link and the text must always be the same message")
	}
}

func TestPrepareReminderRefusesAnUnknownTemplate(t *testing.T) {
	r, id := readyStudent(t)
	if _, err := r.PrepareReminder(id, "threaten", ChannelWhatsApp, "guardian", "", day(0)); err == nil {
		t.Error("an unknown template should be refused")
	}
	if _, err := r.PrepareReminder("st-nobody", "fee-due", ChannelWhatsApp, "guardian", "", day(0)); err == nil {
		t.Error("an unknown student should be refused")
	}
	if _, err := r.PrepareReminder(id, "fee-due", ChannelWhatsApp, "the whole batch", "", day(0)); err == nil {
		t.Error("a recipient other than the student or their guardian should be refused")
	}
}

// TestSentIsTheOperatorsAssertion: a prepared reminder is never a sent one, and
// the only way a row says "sent" is a separate entry the operator appended.
func TestSentIsTheOperatorsAssertion(t *testing.T) {
	r, id := readyStudent(t)
	prepared := mustAppend(t, r, Entry{
		StudentID: id, Kind: KindReminder, OnDate: day(0), Channel: "whatsapp", Note: "fee-overdue",
	})
	for _, e := range r.Live(id) {
		if e.Kind == KindReminderSent {
			t.Fatal("nothing should be marked sent yet")
		}
	}
	mustAppend(t, r, Entry{StudentID: id, Kind: KindReminderSent, OnDate: day(0), About: prepared.ID})

	marked := 0
	for _, e := range r.Live(id) {
		if e.Kind == KindReminderSent && e.About == prepared.ID {
			marked++
		}
	}
	if marked != 1 {
		t.Errorf("sent marks = %d, want 1", marked)
	}
}

func TestTemplatesAreNamedAndExplained(t *testing.T) {
	if len(Templates()) != 4 {
		t.Fatalf("Templates() returns %d drafts", len(Templates()))
	}
	for _, template := range Templates() {
		if template.Key == "" || template.Name == "" || template.Purpose == "" {
			t.Errorf("%+v is missing something a reader needs", template)
		}
	}
}
