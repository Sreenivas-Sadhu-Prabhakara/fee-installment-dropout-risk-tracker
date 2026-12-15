# Fee Installment &amp; Retention Tracker

A free, single-binary tool for coaching centres and vocational institutes that collect fees in installments. It keeps the fee ledger **append-only**, derives every balance by replaying it, and shows — signal by signal, with the numbers and the thresholds — which students the centre might want to go and talk to.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes **no outbound network call of any kind**, and it **never sends a message**.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

## What it does

A centre notices a student has gone once the seat is empty and the fee is unrecoverable. The earliest signs are in records the centre already keeps — a missed installment, a month of thin attendance, two test scores going the wrong way — but they live in three different books and nobody reads them together.

This reads them together, and it does three things.

**It keeps the fee ledger properly.** Every plan, receipt, refund and withdrawal is an entry appended to one list. There is no edit path and no delete path, anywhere: a mistake is corrected by appending a new entry that names the one it supersedes, and both stay visible for ever. **No balance is stored.** What a student owes is worked out each time it is asked for, by replaying the schedule in force against the receipts — which is why appending a correction today puts last September's balance right.

**It flags students, transparently.** Three signals, each with a threshold you set and can change:

```
Flagged: 3 signals fired, and this centre flags at 2 signals

Overdue installments                                            fired
  2 installments overdue · ₹16,333.32 short
  Rule: fires at 2 installments overdue · the setting is "overdueInstallments"
  · Installment 2: due 2026-10-05, ₹0.00 of ₹8,166.66 paid, ₹8,166.66 short, 71 days late
  · Installment 3: due 2026-11-05, ₹0.00 of ₹8,166.66 paid, ₹8,166.66 short, 40 days late

Attendance                                                      fired
  53.8% over the last 30 days (14 of 26 sessions)
  Rule: fires below 60% over the last 30 days · the setting is "attendanceFloorPct"

Test scores                                                     fired
  down 18%, from 80.0% to 65.5%
  Rule: fires at a 15% or larger fall · the setting is "testDropPct"
  · earlier · Unit 1 on 2026-10-05: 80/100 (80.0%)   · recent · Unit 3 on 2026-11-16: 66/100 (66.0%)
  · earlier · Unit 2 on 2026-10-26: 80/100 (80.0%)   · recent · Unit 4 on 2026-12-07: 65/100 (65.0%)
```

**It prepares reminders you send yourself.** A draft, and a `wa.me` or `sms:` link that opens WhatsApp or your messaging app with the text in it. You press send, from your own number. Nothing is marked sent unless you mark it sent.

## Who it's for

Coaching centres, tuition classes, test-prep institutes, computer-training and vocational institutes in **India** and the **Philippines** — anywhere a course fee is collected in installments and the person who chases the fees is also the person who teaches.

## What this is NOT

**There is no risk score.** No percentage, no band, no ranking, no "72% likely to drop out". A signal fired or it did not, and the numbers behind it are printed next to it.

**It is not a prediction, and it is not validated.** The thresholds are round numbers this tool chose. They have never been tested against real dropout outcomes — not your centre's, not anybody's — because this tool has no such data and neither does its author. A flag is a prompt to have a conversation. That sentence is printed on the screen with every assessment and in the export.

**No rule of law is behind any figure here.** Nothing in this tool cites a statute, a board circular or a scheme, because none applies: a private course fee plan and its reminders are a matter between the centre and the family. Every threshold is the centre's own policy, editable, and labelled as such in the interface.

## The rules it implements

There is no regulator in this tool. These are the tool's own rules, each stated in the interface and tested in the repository.

| Rule | Where it lives | Where it comes from |
| --- | --- | --- |
| A fee ledger is append-only: no edit, no delete, no back-dating; a correction is a new entry superseding the original, and both stay visible | `internal/centre/ledger.go` | Open MSME's rule for any legally significant register |
| Every balance is DERIVED by replaying the ledger; no running total is stored anywhere | `internal/centre/balance.go` | the same |
| Money is integer minor units (paise or centavos), never a binary float, with the unit named in the data model and on screen | `internal/centre/money.go` | the same |
| An amount that does not divide evenly: every installment gets the floor, the whole remainder goes on the **first** installment, and the parts always sum to the total exactly | `SplitEvenly`, `RoundingRule` | this tool's own rule, stated and tested |
| Receipts are allocated oldest-due-date first; a payment larger than its installment spills into the next; anything past the end of the schedule is credit | `FeeStateFor` | this tool's own rule |
| A reschedule restates the whole schedule from its effective date; the plan in force on a day is the latest revision effective by then | `FeeStateFor` | this tool's own rule |
| A withdrawal cancels the installments falling due after it; they are shown, struck through, and are out of every total | `FeeStateFor` | this tool's own rule |
| An installment is overdue only after its due date **plus the centre's grace days** have passed; the due day itself is not late | `FeeStateFor`, `graceDays` | this tool's own rule |
| A signal with nothing to measure reports **"no data"**, never "clear"; the assessment is marked incomplete and says so in its headline | `internal/centre/risk.go` | Open MSME's rule that a failure must never look like a success |
| Messages are PREPARED and linked, never sent; "sent" is a separate entry the operator appends themselves | `internal/centre/reminder.go` | Open MSME's rule against outbound calls |

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o fee-installment-dropout-risk-tracker .
./fee-installment-dropout-risk-tracker

# or run it straight from the source directory
go run .

# choose a different port or data file
./fee-installment-dropout-risk-tracker -addr 127.0.0.1:8137 -data ~/centre-fees.json

# run the tests
go test ./...
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./fee-installment-dropout-risk-tracker-data.json` | Path to the local data file. |

Start under **Thresholds &amp; data**: set your centre's name, your currency (₹ or ₱) and your dialling code, then look at every threshold and change the ones that do not match how your centre works. Then add a student and give them a fee plan.

## Where your data is stored, and who can read it

In the single JSON file named by `-data`, printed when the tool starts and shown at the top of the interface. It holds **students' names, phone numbers, guardians' phone numbers, attendance and test scores** — in a coaching centre, frequently personal data about children.

**Exactly who can read it:** the operating-system user account that owns the file, and anyone with administrator or root access to that machine, or to any backup or disk image of it. Nobody else. The file is written with owner-only permissions (`0600`), and it is written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had. There is no account, no login and no second user inside this tool: everyone who can open the page can read every student. If more than one person uses the machine, give each their own OS account, or keep the file on removable media.

Back it up by copying that one file. **Treat that copy as you would the register itself** — it is the same data, with no protection beyond the permissions of wherever you put it.

- **No identifier goes into a log.** The tool logs nothing at all beyond the three startup lines: no request paths, no names, no ids.
- **No identifier goes into an export's file name.** The downloads are `fee-ledger-export.csv` and `retention-review-export.csv`. Their *contents* are your register, so the same care applies.
- **Student ids are random**, not names or roll numbers, so an id in a URL says nothing about a child.
- **Nothing leaves the machine.** The interface is embedded in the binary, the tool binds to the loopback address, and it makes no outbound network call of any kind — no account, no telemetry, no analytics, no update check, no third-party script or font, and no SMS or WhatsApp gateway.

## Reminders: prepared here, sent by you

This tool has no gateway credential and no code path that could send anything. It writes a draft, and builds a `wa.me` or `sms:` link that opens WhatsApp or the messaging app on **your** device with the text already in it. You read it, change it if you like, and press send — so the message comes from your number and reads as a person wrote it.

A prepared message shows as *prepared, not sent*. It is marked sent only when you say you sent it, and the ledger records that as **your** assertion, on the date you made it.

There are four drafts, and they are deliberately flat in tone: the next installment, what is open with an offer to re-plan the dates, a note about missed classes that mentions no money at all, and a thank-you for a payment received. There is no "final notice", no warning about cancelled admission and no mention of default, because a tool that helps a centre lean on a family is a worse tool and not a more effective one. There is no bulk send and no class-wide message, so one student's fee position cannot reach another student.

## Scope and accuracy

- **It knows only what you typed in.** A payment you did not record is a payment the tool thinks you never received; a student with no attendance rows is a student it cannot say anything about, and it says exactly that rather than showing a reassuring number.
- **It is not accounting software and not a receipt book.** The receipt number is yours, from your own book; this is a register of what you collected, not a document you can give a student.
- **It submits nothing and files nothing.** It is connected to no portal, no bank and no payment gateway. Nobody is charged by this tool and no payment is confirmed by it.
- **The flags are not a prediction of anything** and are not validated against outcomes. See *What this is NOT*, above.
- **It does not decide anything about a student.** Do not use a flag to withhold a result, exclude anybody from a class, or justify a decision to a family. It exists so that somebody picks up the phone.
- **Students and their families are entitled to know** that their attendance, marks and fee position are kept and looked at. That conversation is yours to have; this tool cannot have it for you.

MIT licensed.
