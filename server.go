package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/fee-installment-dropout-risk-tracker/internal/centre"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large: the biggest thing it posts is a fee plan of a few dozen installments.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading a child's record.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/student", s.handleStudent)
	s.mux.HandleFunc("GET /api/plan-preview", s.handlePlanPreview)
	s.mux.HandleFunc("GET /api/reminder", s.handleReminder)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleLedgerCSV)
	s.mux.HandleFunc("GET /api/review.csv", s.handleReviewCSV)

	s.mux.HandleFunc("POST /api/student", s.handleAddStudent)
	s.mux.HandleFunc("POST /api/entry", s.handleAppendEntry)
	s.mux.HandleFunc("PUT /api/params", s.handlePutParams)
}

// ---------- reads ----------

type stateResponse struct {
	Today        centre.Date       `json:"today"`
	DataFile     string            `json:"dataFile"`
	Params       centre.Params     `json:"params"`
	Defaults     centre.Params     `json:"defaults"`
	Bases        []centre.Basis    `json:"bases"`
	Currencies   []centre.Currency `json:"currencies"`
	Templates    []centre.Template `json:"templates"`
	Students     []centre.Student  `json:"students"`
	RoundingRule string            `json:"roundingRule"`
	Disclaimer   string            `json:"disclaimer"`
	NeverSends   string            `json:"neverSends"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:        centre.Today(),
		DataFile:     s.store.Path(),
		Defaults:     centre.DefaultParams(),
		Bases:        centre.Bases(),
		Currencies:   centre.Currencies(),
		Templates:    centre.Templates(),
		Students:     []centre.Student{},
		RoundingRule: centre.RoundingRule,
		Disclaimer:   centre.Disclaimer,
		NeverSends:   centre.NeverSends,
	}
	s.store.Read(func(register *centre.Register) {
		out.Params = register.Params
		out.Students = append(out.Students, register.Students...)
	})
	writeJSON(w, http.StatusOK, out)
}

// boardRow is one student on the review board.
type boardRow struct {
	Student     centre.Student    `json:"student"`
	Fee         centre.FeeState   `json:"fee"`
	Assessment  centre.Assessment `json:"assessment"`
	LastContact centre.Date       `json:"lastContact"`
}

type boardResponse struct {
	AsOf       centre.Date  `json:"asOf"`
	Rows       []boardRow   `json:"rows"`
	Flagged    int          `json:"flagged"`
	Incomplete int          `json:"incomplete"`
	Withdrawn  int          `json:"withdrawn"`
	Overdue    centre.Minor `json:"overdue"`
	Disclaimer string       `json:"disclaimer"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := boardResponse{AsOf: asOf, Rows: []boardRow{}, Disclaimer: centre.Disclaimer}
	s.store.Read(func(register *centre.Register) {
		for _, student := range register.Students {
			row := boardRow{
				Student:    student,
				Fee:        register.FeeStateFor(student.ID, asOf),
				Assessment: register.Assess(student.ID, asOf),
			}
			for _, e := range register.Live(student.ID) {
				if e.Kind == centre.KindReminderSent && e.OnDate.After(row.LastContact) {
					row.LastContact = e.OnDate
				}
			}
			out.Rows = append(out.Rows, row)
		}
	})

	// Worst first — and an incomplete assessment ranks above a clean one,
	// because a student nobody has recorded anything about is not a student
	// who is doing well.
	sort.SliceStable(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		if a.Assessment.Flagged != b.Assessment.Flagged {
			return a.Assessment.Flagged
		}
		if a.Assessment.Fired != b.Assessment.Fired {
			return a.Assessment.Fired > b.Assessment.Fired
		}
		if a.Assessment.Complete != b.Assessment.Complete {
			return !a.Assessment.Complete
		}
		if a.Fee.OverdueAmount != b.Fee.OverdueAmount {
			return a.Fee.OverdueAmount > b.Fee.OverdueAmount
		}
		return a.Student.Name < b.Student.Name
	})

	for _, row := range out.Rows {
		if row.Assessment.Flagged {
			out.Flagged++
		}
		if !row.Assessment.Complete {
			out.Incomplete++
		}
		if row.Fee.Withdrawn {
			out.Withdrawn++
		}
		out.Overdue += row.Fee.OverdueAmount
	}
	writeJSON(w, http.StatusOK, out)
}

type studentResponse struct {
	Student      centre.Student    `json:"student"`
	Fee          centre.FeeState   `json:"fee"`
	Assessment   centre.Assessment `json:"assessment"`
	Entries      []entryView       `json:"entries"`
	SentMarks    map[string]string `json:"sentMarks"`
	RoundingRule string            `json:"roundingRule"`
}

// entryView is an entry plus the two things a reader needs that the entry
// itself does not carry: whether a later correction replaced it, and the kind
// of row it is in words.
type entryView struct {
	centre.Entry
	Superseded bool `json:"superseded"`
}

func (s *Server) handleStudent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var out studentResponse
	found := false
	s.store.Read(func(register *centre.Register) {
		student, ok := register.Student(id)
		if !ok {
			return
		}
		found = true
		out.Student = student
		out.Fee = register.FeeStateFor(id, asOf)
		out.Assessment = register.Assess(id, asOf)
		out.RoundingRule = centre.RoundingRule
		out.Entries = []entryView{}
		out.SentMarks = map[string]string{}
		for _, e := range register.EntriesFor(id) {
			out.Entries = append(out.Entries, entryView{Entry: e, Superseded: register.IsSuperseded(e.ID)})
			if e.Kind == centre.KindReminderSent && e.About != "" {
				out.SentMarks[e.About] = e.OnDate.String()
			}
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no student with that id is on this register"))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type planPreviewResponse struct {
	Installments []centre.Installment `json:"installments"`
	Total        centre.Minor         `json:"total"`
	RoundingRule string               `json:"roundingRule"`
}

func (s *Server) handlePlanPreview(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	total, err := centre.ParseMinor(query.Get("total"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	count, err := strconv.Atoi(strings.TrimSpace(query.Get("count")))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a number of installments", query.Get("count")))
		return
	}
	firstDueOn, err := centre.ParseDate(query.Get("firstDueOn"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	everyMonths := 1
	if raw := strings.TrimSpace(query.Get("everyMonths")); raw != "" {
		everyMonths, err = strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a number of months", raw))
			return
		}
	}

	installments, err := centre.BuildPlan(total, count, firstDueOn, everyMonths)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := planPreviewResponse{Installments: installments, RoundingRule: centre.RoundingRule}
	for _, i := range installments {
		out.Total += i.Amount
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReminder(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	channel, err := centre.ParseChannel(query.Get("channel"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var out centre.Prepared
	var prepErr error
	s.store.Read(func(register *centre.Register) {
		out, prepErr = register.PrepareReminder(
			strings.TrimSpace(query.Get("student")),
			strings.TrimSpace(query.Get("template")),
			channel,
			query.Get("to"),
			query.Get("text"),
			asOf,
		)
	})
	if prepErr != nil {
		writeError(w, http.StatusBadRequest, prepErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+centre.LedgerFileName+`"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the centre simply downloads it again.
	s.store.Read(func(register *centre.Register) {
		_ = centre.WriteLedgerCSV(w, register)
	})
}

func (s *Server) handleReviewCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+centre.ReviewFileName+`"`)
	s.store.Read(func(register *centre.Register) {
		_ = centre.WriteReviewCSV(w, register, asOf)
	})
}

// ---------- writes ----------

func (s *Server) handleAddStudent(w http.ResponseWriter, r *http.Request) {
	var in centre.Student
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved centre.Student
	if err := s.store.Write(func(register *centre.Register) error {
		var err error
		saved, err = register.AddStudent(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleAppendEntry is the only write path into the ledger. There is no update
// handler and no delete handler, by design: a mistake is corrected by posting
// another entry that names the one it supersedes.
func (s *Server) handleAppendEntry(w http.ResponseWriter, r *http.Request) {
	var in centre.Entry
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved centre.Entry
	if err := s.store.Write(func(register *centre.Register) error {
		var err error
		saved, err = register.Append(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutParams(w http.ResponseWriter, r *http.Request) {
	var in centre.Params
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *centre.Register) error {
		currency, err := centre.ParseCurrency(in.Currency.Code)
		if err != nil {
			return err
		}
		in.Currency = currency
		if err := in.Validate(); err != nil {
			return err
		}
		register.Params = in.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to look back — "where was this student
// at the end of last term?".
func asOfParam(r *http.Request) (centre.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return centre.Today(), nil
	}
	parsed, err := centre.ParseDate(raw)
	if err != nil {
		return centre.Date{}, err
	}
	if parsed.Zero() {
		return centre.Today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
