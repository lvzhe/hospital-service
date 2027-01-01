package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForms(t *testing.T) {
	f := seedForm()
	if !validForm(f) {
		t.Fatal("seed")
	}
	a := Answers{"sex": "F", "height": `{"Unit":"ft","Ft":"5","In":"0"}`, "lmp": "unknown", "preg": "no", "weeks": "hidden", "reason": "test"}
	cleanA, e := clean(f, a, true)
	if e != "" || cleanA["weeks"] != "" {
		t.Fatal(e)
	}
	for _, bad := range []string{"12", "", "-1"} {
		a["height"] = `{"Unit":"ft","Ft":"5","In":"` + bad + `"}`
		if _, e := clean(f, a, true); e != "height" {
			t.Error(bad)
		}
	}
	delete(a, "height")
	a["lmp"] = "2999-10-11"
	if _, e := clean(f, a, true); e != "lmp" {
		t.Fatal(e)
	}
	f.Questions[1].Label["es"] = ""
	if validForm(f) {
		t.Error("missing translation")
	}
}
func TestFlow(t *testing.T) {
	t.Setenv("DEMO", "1")
	s := State{Forms: []Form{seedForm()}, Accounts: map[string]Account{}}
	seedDemo(&s)
	nurse := Account{Role: "nurse"}
	doctor := Account{Role: "doctor"}
	v := &s.Visits[1]
	if v.change(nurse, Action{Op: "checkin"}) != "" || v.change(nurse, Action{Op: "checkin"}) == "" || len(v.Orders) != 1 {
		t.Fatal("check-in")
	}
	if v.change(doctor, Action{Op: "close"}) != "missingVitals" {
		t.Error("missing checks")
	}
	if v.change(nurse, Action{Op: "order", Kind: "us", Item: "US", Details: "test"}) == "" {
		t.Error("nurse signing")
	}
	oid := v.Orders[0].ID
	for _, x := range []Action{{Op: "reading", Kind: "weight", Details: "62", Unit: "kg"}, {Op: "reading", Kind: "bp", Details: "118/75", Unit: "mmHg"}, {Op: "result", OrderID: oid, Details: "test"}, {Op: "approve", OrderID: oid, Details: "verified"}, {Op: "close"}, {Op: "result", OrderID: oid, Details: "updated", Correction: "amended"}} {
		if e := v.change(doctor, x); e != "" {
			t.Fatal(x.Op, e)
		}
	}
	if len(v.Orders[0].Reports) != 2 || v.Orders[0].Status != "review" {
		t.Fatal("amendment")
	}
	if _, e := s.apply(doctor, Action{Op: "close", ID: v.ID, Revision: 0}); e != "conflict" {
		t.Error("stale update")
	}
}
func TestWorklist(t *testing.T) {
	d := t.TempDir()
	if p := os.Getenv("TEST_EXPORT"); p != "" {
		d = p
	}
	v := Visit{Patient: "TEST", Profile: Profile{Name: "Demo", DOB: "1990-01-01"}}
	o := order("us", "US", "test", "", "test")
	if writeWL(d, v, o) != nil || writeWL(d, v, o) != nil {
		t.Fatal("export")
	}
	paths, _ := filepath.Glob(d + "/*.wl")
	if len(paths) != 1 {
		t.Error("duplicate")
	}
}
func TestIsolation(t *testing.T) {
	t.Setenv("DEMO", "1")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("SQLITE_PATH", ":memory:")
	db, e := openDB()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	a := newApp(db)
	var cookie *http.Cookie
	call := func(path, body string) string {
		r := httptest.NewRequest("POST", "/api/"+path, strings.NewReader(body))
		r.Header.Set("X-Clinic", "1")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if c := w.Result().Cookies(); len(c) > 0 {
			cookie = c[0]
		}
		return w.Body.String()
	}
	call("code", `{"Contact":"test@example.invalid"}`)
	call("login", `{"Contact":"test@example.invalid","Code":"123456"}`)
	var res struct{ Visits []Visit }
	json.Unmarshal([]byte(call("state", "{}")), &res)
	if len(res.Visits) != 1 || res.Visits[0].Patient == "" || len(res.Visits[0].Orders) > 0 {
		t.Fatal("patient scope")
	}
}

func TestScopePriority(t *testing.T) {
	generic, first, follow := seedForm(), seedForm(), seedForm()
	generic.Scope, first.Scope, follow.Scope = "all", "first", "return"
	s := State{Forms: []Form{generic, first, follow}}
	u := Account{ID: uid(), Role: "patient"}
	v := s.newVisit(u)
	if v.Form.Scope != "first" {
		t.Fatal("expected first visit form")
	}
	s.Visits = []Visit{v}
	if s.newVisit(u).Form.Scope != "return" {
		t.Fatal("expected follow-up form")
	}
	s.Forms[2].Status = "retired"
	if s.newVisit(u).Form.Scope != "all" {
		t.Fatal("expected fallback")
	}
}

func TestDemoIsolation(t *testing.T) {
	t.Setenv("DEMO", "1")
	t.Setenv("DATABASE_URL", "invalid")
	db, err := openDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var path string
	if err = db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil || path != "" {
		t.Fatalf("expected private in-memory database, got %q %v", path, err)
	}
}

func TestUSAddress(t *testing.T) {
	p := Profile{Street: " 123 Example St ", Unit: "Apt 4B", City: "Boston", State: "ma", ZIP: "021081234"}
	if !p.normalizeAddress(true) || p.Address != "123 Example St, Apt 4B, Boston, MA 02108-1234" {
		t.Fatal(p)
	}
	for _, a := range []Profile{{}, {Address: "Legacy text"}} {
		if !a.normalizeAddress(true) || a.Street != "" {
			t.Fatal(a)
		}
	}
	p.Unit = ""
	p.ZIP = "02108"
	if !p.normalizeAddress(true) || p.Address != "123 Example St, Boston, MA 02108" {
		t.Fatal(p)
	}
	p.State = "XX"
	if p.normalizeAddress(true) {
		t.Fatal("invalid state")
	}
	p.State = "MA"
	p.ZIP = "1234"
	if !p.normalizeAddress(false) || p.normalizeAddress(true) {
		t.Fatal("incomplete draft")
	}
	p.City = ""
	p.ZIP = "02108"
	if p.normalizeAddress(true) {
		t.Fatal("missing city")
	}
}

func TestUSProfile(t *testing.T) {
	p := Profile{FirstName: " Ana ", MiddleName: "María", LastName: "De Leon", DOB: "1990-01-02", Phone: "(213) 555-0123", ReportedLb: "120.5", Coverage: "insured", Member: "001", Insurance: "Test", Holder: "self"}
	if e := p.normalize(true); e != "" || p.Name != "Ana María De Leon" || p.dicomName() != "De Leon^Ana^María" || p.Phone != "+12135550123" {
		t.Fatal(e, p)
	}
	p.MiddleName = ""
	if p.normalize(true) != "" || p.Name != "Ana De Leon" || p.dicomName() != "De Leon^Ana" {
		t.Fatal(p)
	}
	p.Holder = "spouse"
	if p.normalize(true) != "insuranceInvalid" {
		t.Fatal("missing subscriber")
	}
	p.SubscriberName = "Test Case"
	p.SubscriberDOB = "1980-10-14"
	if p.normalize(true) != "" {
		t.Fatal("dependent rejected")
	}
	for _, mode := range []string{"selfPay", ""} {
		p.Coverage = mode
		p.Member = "123"
		p.CardBack = "hidden"
		if p.normalize(true) != "" || p.Member != "" || p.CardBack != "" || p.SubscriberName != "" {
			t.Fatal("stale coverage")
		}
	}
	p.Phone = "1234"
	if p.normalize(false) != "" || p.normalize(true) != "phoneInvalid" {
		t.Fatal("phone validation")
	}
	p.Phone = ""
	p.LastName = ""
	if p.normalize(true) != "nameInvalid" {
		t.Fatal("missing last name")
	}
}
func TestPhoneFormats(t *testing.T) {
	for _, n := range []string{"2135550123", "1-213-555-0123", "+1 (213) 555-0123", "213.555.0123"} {
		if usPhone(n) != "+12135550123" {
			t.Fatal(n)
		}
	}
	for _, n := range []string{"213-555", "2135550123abc", "213-055-0123", "1234567890"} {
		if usPhone(n) != "" {
			t.Fatal(n)
		}
	}
}

func TestVitals(t *testing.T) {
	v := Visit{Status: "active"}
	nurse := Account{ID: "test", Role: "nurse"}
	x := Action{Op: "reading", Kind: "bp", Unit: "mmHg", Systolic: "118", Diastolic: "76", Pulse: "72"}
	for _, bad := range []string{"0", "-7", "1.5", "NaN", "1e2"} {
		y := x
		y.Pulse = bad
		if v.change(nurse, y) != "pulseInvalid" {
			t.Fatal(bad)
		}
	}
	y := x
	y.Diastolic = ""
	if v.change(nurse, y) != "pressureInvalid" || len(v.Readings) != 0 {
		t.Fatal("partial measurement")
	}
	if v.change(nurse, Action{Op: "reading", Kind: "pulse", Unit: "bpm", Pulse: "73"}) != "" || len(v.missing()) != 2 {
		t.Fatal("pulse cannot satisfy bp")
	}
	if v.change(nurse, x) != "" || len(v.missing()) != 1 {
		t.Fatal("combined measurement")
	}
	r := v.Readings[1]
	if r.Value != "118/76" || r.Systolic != "118" || r.Diastolic != "76" || r.Pulse != "72" || r.By != nurse.ID {
		t.Fatal(r)
	}
	x.Pulse = ""
	if v.change(nurse, x) != "" || v.Readings[2].Pulse != "" {
		t.Fatal("optional pulse")
	}
}

func TestRegistrationSnapshots(t *testing.T) {
	s := State{Forms: []Form{seedForm()}}
	u := Account{ID: "one", Role: "patient", Contact: "+12135550123"}
	other := Account{ID: "two", Role: "patient"}
	if _, msg := s.apply(u, Action{Op: "start"}); msg != "profileRequired" {
		t.Fatal(msg)
	}
	p := Profile{FirstName: "Demo", LastName: "Case", DOB: "1990-02-01", ReportedLb: "125"}
	if _, msg := s.apply(u, Action{Op: "draftProfile", Profile: p}); msg != "" || s.registration(u).Complete {
		t.Fatal(msg)
	}
	if _, msg := s.apply(u, Action{Op: "saveProfile", Profile: p, Revision: 1}); msg != "" {
		t.Fatal(msg)
	}
	if len(s.Visits) != 0 || s.registration(other).Complete || s.registration(u).Profile.ReportedLb != "" {
		t.Fatal("registration isolation")
	}
	if _, msg := s.apply(u, Action{Op: "saveProfile", Profile: p, Revision: 1}); msg != "conflict" {
		t.Fatal(msg)
	}
	id, msg := s.apply(u, Action{Op: "start"})
	if msg != "" {
		t.Fatal(msg)
	}
	p.LastName = "New"
	if _, msg = s.apply(u, Action{Op: "saveProfile", Profile: p, Revision: 2}); msg != "" {
		t.Fatal(msg)
	}
	_, msg = s.apply(u, Action{Op: "submit", ID: id, Revision: 1, Language: "en", Profile: Profile{Name: "Untrusted"}, ReportedLb: "130", Answers: Answers{"sex": "F", "reason": "test", "preg": "unsure", "lmp": "unknown"}})
	if msg != "" {
		t.Fatal(msg)
	}
	p.LastName = "Changed"
	if _, msg = s.apply(u, Action{Op: "saveProfile", Profile: p, Revision: 3}); msg != "" {
		t.Fatal(msg)
	}
	if s.Visits[0].Profile.Name != "Demo New" || s.Visits[0].Profile.ReportedLb != "130" || s.newVisit(u).Profile.Name != "Demo Changed" || s.newVisit(u).Profile.ReportedLb != "" {
		t.Fatal("visit snapshot")
	}
	delete(s.Profiles, u.ID)
	if rec := s.registration(u); !rec.Complete || rec.Profile.Name != "Demo New" || rec.Profile.ReportedLb != "" {
		t.Fatal("legacy profile")
	}
}
