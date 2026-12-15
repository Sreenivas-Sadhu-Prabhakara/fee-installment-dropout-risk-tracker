package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/fee-installment-dropout-risk-tracker/internal/centre"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	return NewServer(store, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html>")}})
}

func do(t *testing.T, s *Server, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	out := map[string]any{}
	if strings.Contains(rec.Header().Get("Content-Type"), "json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s returned unparseable JSON: %v\n%s", method, path, err, rec.Body.String())
		}
	}
	return rec, out
}

func addStudent(t *testing.T, s *Server, name string) string {
	t.Helper()
	rec, out := do(t, s, "POST", "/api/student", map[string]any{
		"name": name, "course": "Class 10 Mathematics", "guardianPhone": "+91 98765 43210",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/student = %d: %s", rec.Code, rec.Body.String())
	}
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("no id came back: %v", out)
	}
	return id
}

func TestStateAndParams(t *testing.T) {
	s := newTestServer(t)

	rec, out := do(t, s, "GET", "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/state = %d", rec.Code)
	}
	for _, key := range []string{"today", "dataFile", "params", "defaults", "bases", "templates", "roundingRule", "disclaimer", "neverSends"} {
		if _, ok := out[key]; !ok {
			t.Errorf("the state has no %q", key)
		}
	}
	if !strings.Contains(out["disclaimer"].(string), "not a prediction") {
		t.Error("the state must carry the disclaimer so the interface cannot forget it")
	}

	// A threshold the centre can change.
	rec, _ = do(t, s, "PUT", "/api/params", map[string]any{
		"centreName": "Vidya Coaching", "currency": map[string]any{"code": "PHP"},
		"countryCode": "63", "graceDays": 3, "overdueInstallments": 1,
		"attendanceWindowDays": 45, "attendanceFloorPct": 75,
		"testsPerSide": 2, "testDropPct": 10, "flagAtSignals": 1,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/params = %d: %s", rec.Code, rec.Body.String())
	}
	_, out = do(t, s, "GET", "/api/state", nil)
	params := out["params"].(map[string]any)
	if params["attendanceFloorPct"].(float64) != 75 {
		t.Errorf("params did not stick: %v", params)
	}
	if params["currency"].(map[string]any)["symbol"].(string) != "₱" {
		t.Errorf("the currency symbol did not follow the code: %v", params["currency"])
	}

	// And one it cannot.
	rec, out = do(t, s, "PUT", "/api/params", map[string]any{"flagAtSignals": 9, "attendanceFloorPct": 60,
		"overdueInstallments": 2, "attendanceWindowDays": 30, "testsPerSide": 2, "testDropPct": 15, "countryCode": "91"})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("flagging at 9 of 3 signals = %d, want 400", rec.Code)
	}
	if !strings.Contains(out["error"].(string), "three signals") {
		t.Errorf("error = %v", out["error"])
	}
}

func TestLedgerIsAppendOnlyOverHTTP(t *testing.T) {
	s := newTestServer(t)
	id := addStudent(t, s, "Asha K")

	rec, plan := do(t, s, "POST", "/api/entry", map[string]any{
		"studentId": id, "kind": "plan", "onDate": centre.AddDays(centre.Today(), -90).String(),
		"installments": []map[string]any{
			{"label": "1st", "dueOn": centre.AddDays(centre.Today(), -60).String(), "amount": 500000},
			{"label": "2nd", "dueOn": centre.AddDays(centre.Today(), -30).String(), "amount": 500000},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST a plan = %d: %s", rec.Code, rec.Body.String())
	}
	if plan["seq"].(float64) != 1 {
		t.Errorf("seq = %v, want 1", plan["seq"])
	}

	// There is no route that edits or deletes a row.
	for _, probe := range []struct{ method, path string }{
		{"PUT", "/api/entry"},
		{"DELETE", "/api/entry"},
		{"DELETE", "/api/student"},
		{"PATCH", "/api/entry"},
	} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(probe.method, probe.path, nil))
		if rec.Code == http.StatusOK {
			t.Errorf("%s %s answered 200; this ledger has no edit or delete path", probe.method, probe.path)
		}
	}

	// A receipt dated tomorrow is refused with a readable reason.
	rec, out := do(t, s, "POST", "/api/entry", map[string]any{
		"studentId": id, "kind": "receipt", "onDate": centre.AddDays(centre.Today(), 1).String(), "amount": 100000,
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "in the future") {
		t.Errorf("a future receipt = %d %v", rec.Code, out["error"])
	}

	// A body with a field the API does not know is refused rather than
	// silently ignored — a typo in a field name must not lose a payment.
	rec, _ = do(t, s, "POST", "/api/entry", map[string]any{
		"studentId": id, "kind": "receipt", "onDate": centre.Today().String(), "ammount": 100000,
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a misspelled field = %d, want 400", rec.Code)
	}
}

func TestStudentViewAndBoard(t *testing.T) {
	s := newTestServer(t)
	id := addStudent(t, s, "Asha K")
	quiet := addStudent(t, s, "Quiet Student")

	mustPost := func(body map[string]any) {
		t.Helper()
		rec, out := do(t, s, "POST", "/api/entry", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST %v = %d: %v", body["kind"], rec.Code, out["error"])
		}
	}
	back := func(n int) string { return centre.AddDays(centre.Today(), -n).String() }

	mustPost(map[string]any{"studentId": id, "kind": "plan", "onDate": back(120), "installments": []map[string]any{
		{"label": "1st", "dueOn": back(90), "amount": 500000},
		{"label": "2nd", "dueOn": back(60), "amount": 500000},
		{"label": "3rd", "dueOn": back(30), "amount": 500000},
	}})
	mustPost(map[string]any{"studentId": id, "kind": "receipt", "onDate": back(88), "amount": 500000, "method": "upi"})
	mustPost(map[string]any{"studentId": id, "kind": "attendance", "onDate": back(5), "sessions": 10, "attended": 4})

	rec, out := do(t, s, "GET", "/api/student?id="+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/student = %d", rec.Code)
	}
	fee := out["fee"].(map[string]any)
	if fee["outstanding"].(float64) != 1000000 {
		t.Errorf("outstanding = %v paise, want 1000000", fee["outstanding"])
	}
	assessment := out["assessment"].(map[string]any)
	if assessment["flagged"] != true || assessment["fired"].(float64) != 2 {
		t.Errorf("assessment = %v", assessment)
	}
	// Transparency: every signal arrives with its threshold and its values.
	for _, raw := range assessment["signals"].([]any) {
		signal := raw.(map[string]any)
		if signal["threshold"] == "" || signal["observed"] == "" {
			t.Errorf("signal %v is missing its threshold or its values", signal["key"])
		}
	}
	if _, hasScore := assessment["score"]; hasScore {
		t.Error("an assessment must not carry a risk score")
	}

	rec, out = do(t, s, "GET", "/api/board", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/board = %d", rec.Code)
	}
	rows := out["rows"].([]any)
	if len(rows) != 2 {
		t.Fatalf("got %d rows", len(rows))
	}
	first := rows[0].(map[string]any)["student"].(map[string]any)
	if first["id"] != id {
		t.Errorf("the flagged student should sort first, got %v", first["name"])
	}
	if out["flagged"].(float64) != 1 || out["incomplete"].(float64) != 2 {
		t.Errorf("counts = flagged %v incomplete %v, want 1 and 2", out["flagged"], out["incomplete"])
	}
	_ = quiet

	rec, _ = do(t, s, "GET", "/api/student?id=st-nobody", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("an unknown student = %d, want 404", rec.Code)
	}
	rec, _ = do(t, s, "GET", "/api/board?asOf=2026-02-30", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an impossible asOf = %d, want 400", rec.Code)
	}
}

func TestPlanPreviewAppliesTheRoundingRule(t *testing.T) {
	s := newTestServer(t)
	rec, out := do(t, s, "GET", "/api/plan-preview?total=24500&count=3&firstDueOn=2026-07-05&everyMonths=1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/plan-preview = %d: %s", rec.Code, rec.Body.String())
	}
	if out["total"].(float64) != 2450000 {
		t.Errorf("total = %v, want 2450000 paise", out["total"])
	}
	first := out["installments"].([]any)[0].(map[string]any)
	if first["amount"].(float64) != 816668 {
		t.Errorf("the first installment = %v, want the remainder on it", first["amount"])
	}
	if !strings.Contains(out["roundingRule"].(string), "FIRST installment") {
		t.Error("the preview must state the rule it used")
	}

	rec, out = do(t, s, "GET", "/api/plan-preview?total=abc&count=3&firstDueOn=2026-07-05", nil)
	if rec.Code != http.StatusBadRequest || out["error"] == nil {
		t.Errorf("a total that is not an amount = %d", rec.Code)
	}
}

func TestReminderEndpointPreparesAndNeverSends(t *testing.T) {
	s := newTestServer(t)
	id := addStudent(t, s, "Asha K")
	back := func(n int) string { return centre.AddDays(centre.Today(), -n).String() }
	do(t, s, "POST", "/api/entry", map[string]any{"studentId": id, "kind": "plan", "onDate": back(120),
		"installments": []map[string]any{{"label": "1st", "dueOn": back(60), "amount": 500000}}})

	rec, out := do(t, s, "GET", "/api/reminder?student="+id+"&template=fee-overdue&channel=whatsapp&to=guardian", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/reminder = %d: %s", rec.Code, rec.Body.String())
	}
	if out["status"] != "prepared" {
		t.Errorf("status = %v", out["status"])
	}
	if !strings.HasPrefix(out["link"].(string), "https://wa.me/919876543210?text=") {
		t.Errorf("link = %v", out["link"])
	}
	if !strings.Contains(out["notice"].(string), "never sends") {
		t.Errorf("notice = %v", out["notice"])
	}

	rec, _ = do(t, s, "GET", "/api/reminder?student="+id+"&template=fee-overdue&channel=pigeon", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an invented channel = %d, want 400", rec.Code)
	}
}

func TestExportsAndFileNames(t *testing.T) {
	s := newTestServer(t)
	id := addStudent(t, s, "Asha K")
	do(t, s, "POST", "/api/entry", map[string]any{"studentId": id, "kind": "receipt",
		"onDate": centre.Today().String(), "amount": 500000})

	for _, probe := range []struct{ path, filename, carries string }{
		{"/api/ledger.csv", centre.LedgerFileName, "never sends"},
		{"/api/review.csv", centre.ReviewFileName, "not a prediction"},
	} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", probe.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", probe.path, rec.Code)
		}
		disposition := rec.Header().Get("Content-Disposition")
		if !strings.Contains(disposition, probe.filename) {
			t.Errorf("%s offers %q, want %q", probe.path, disposition, probe.filename)
		}
		// Trap 9: no student name or id in the download's name.
		if strings.Contains(disposition, "Asha") || strings.Contains(disposition, id) {
			t.Errorf("%s puts a student identifier in the file name: %q", probe.path, disposition)
		}
		if !strings.Contains(rec.Body.String(), probe.carries) {
			t.Errorf("%s does not carry its notice", probe.path)
		}
	}
}

func TestSecurityHeadersAndUI(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestDataFilePermissionsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.json")

	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("opening the tool should not create a file until something is saved")
	}

	var id string
	if err := store.Write(func(r *centre.Register) error {
		student, err := r.AddStudent(centre.Student{Name: "Asha K", Course: "Spoken English"})
		id = student.ID
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := store.Write(func(r *centre.Register) error {
		_, err := r.Append(centre.Entry{StudentID: id, Kind: centre.KindReceipt,
			OnDate: centre.Today(), Amount: 816668, Method: "cash"})
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("the data file is %v; a file of children's records is owner-only", perm)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	reopened.Read(func(r *centre.Register) {
		if len(r.Students) != 1 || len(r.Entries) != 1 {
			t.Fatalf("after reopening: %d students, %d entries", len(r.Students), len(r.Entries))
		}
		// Money came back as the exact integer it went out as.
		if r.Entries[0].Amount != 816668 {
			t.Errorf("amount = %d, want 816668 paise exactly", r.Entries[0].Amount)
		}
		if r.NextSeq != 2 {
			t.Errorf("nextSeq = %d, want 2", r.NextSeq)
		}
	})

	// A file that will not parse stops the tool rather than presenting an
	// empty register, which would look like a centre with no students.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("a corrupt data file should stop the tool, loudly")
	}
}
