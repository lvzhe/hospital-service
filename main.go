package main

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type session struct {
	User  Account
	Until time.Time
}
type challenge struct {
	Code     string
	At       time.Time
	Attempts int
}
type App struct {
	mu       sync.Mutex
	db       *sql.DB
	sessions map[string]session
	codes    map[string]challenge
	roles    map[string]string
}

func demo() bool { return os.Getenv("DEMO") == "1" }
func respond(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, err string) { respond(w, 400, map[string]string{"error": err}) }
func newApp(db *sql.DB) *App {
	a := &App{db: db, sessions: map[string]session{}, codes: map[string]challenge{}, roles: map[string]string{}}
	if raw := os.Getenv("STAFF_JSON"); raw != "" {
		if json.Unmarshal([]byte(raw), &a.roles) != nil {
			panic("invalid STAFF_JSON")
		}
	}
	for k, r := range a.roles {
		if n := usPhone(k); n != "" && k != n {
			if prior, ok := a.roles[n]; ok && prior != r {
				panic("conflicting staff phone roles")
			}
			a.roles[n] = r
		}
	}
	if demo() {
		for _, r := range []string{"doctor", "nurse", "admin"} {
			a.roles[r+"@example.invalid"] = r
		}
	}
	return a
}

var contactPattern = regexp.MustCompile(`^([+]?[0-9]{7,15}|[^ @]+@[^ @]+[.][^ @]+)$`)

func (a *App) auth(w http.ResponseWriter, r *http.Request) {
	var x struct{ Contact, Code string }
	if json.NewDecoder(r.Body).Decode(&x) != nil {
		fail(w, "invalid")
		return
	}
	c := strings.ToLower(strings.TrimSpace(x.Contact))
	if !strings.Contains(c, "@") {
		c = usPhone(c)
		if c == "" {
			fail(w, "phoneInvalid")
			return
		}
	}
	if len(c) > 254 || !contactPattern.MatchString(c) {
		fail(w, "contact")
		return
	}
	ch := a.codes[c]
	if r.URL.Path == "/api/code" {
		if !demo() && time.Since(ch.At) < time.Minute {
			fail(w, "slow")
			return
		}
		n, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			fail(w, "retry")
			return
		}
		code := fmt.Sprintf("%06d", n)
		if demo() {
			code = "123456"
		} else {
			url := os.Getenv("OTP_WEBHOOK")
			if !strings.HasPrefix(url, "https://") || os.Getenv("OTP_TOKEN") == "" {
				fail(w, "delivery")
				return
			}
			body, _ := json.Marshal(map[string]string{"contact": c, "code": code})
			req, err := http.NewRequest("POST", url, bytes.NewReader(body))
			if err != nil {
				fail(w, "delivery")
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+os.Getenv("OTP_TOKEN"))
			client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			res, err := client.Do(req)
			if err != nil {
				fail(w, "delivery")
				return
			}
			res.Body.Close()
			if res.StatusCode/100 != 2 {
				fail(w, "delivery")
				return
			}
		}
		a.codes[c] = challenge{code, time.Now(), 0}
		respond(w, 200, true)
		return
	}
	if ch.Code == "" || ch.Attempts >= 5 || time.Since(ch.At) > 5*time.Minute || ch.Code != x.Code {
		ch.Attempts++
		if ch.Code != "" {
			a.codes[c] = ch
		}
		fail(w, "otp")
		return
	}
	delete(a.codes, c)
	s, n, err := a.load()
	if err != nil {
		fail(w, "db")
		return
	}
	role := a.roles[c]
	if role == "" {
		role = "patient"
	}
	if !one(role, "admin", "doctor", "nurse", "patient") {
		fail(w, "denied")
		return
	}
	// Resolve existing ten- and eleven-digit account keys before creating a patient.
	key := c
	if strings.HasPrefix(c, "+1") && !strings.Contains(c, "@") {
		for _, alias := range []string{c[1:], c[2:]} {
			if old, ok := s.Accounts[alias]; ok {
				if current, exists := s.Accounts[key]; exists && current.ID != old.ID {
					fail(w, "conflict")
					return
				}
				key = alias
			}
		}
	}
	u := s.Accounts[key]
	if u.ID == "" {
		u = Account{uid(), role, c}
	}
	u.Role = role
	s.Accounts[key] = u
	if a.commit(s, n, u, "login", u.ID) != nil {
		fail(w, "conflict")
		return
	}
	token := uid() + uid()
	a.sessions[token] = session{u, time.Now().Add(8 * time.Hour)}
	http.SetCookie(w, &http.Cookie{Name: "clinic", Value: token, Path: "/", HttpOnly: true, Secure: !demo(), SameSite: http.SameSiteStrictMode})
	respond(w, 200, u)
}
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == "GET" && r.URL.Path == "/api/info" {
		respond(w, 200, map[string]bool{"Demo": demo()})
		return
	}
	if r.Method != "POST" || r.Header.Get("X-Clinic") != "1" {
		w.WriteHeader(403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 7<<20)
	a.mu.Lock()
	defer a.mu.Unlock()
	if one(r.URL.Path, "/api/code", "/api/login") {
		a.auth(w, r)
		return
	}
	ck, _ := r.Cookie("clinic")
	if ck == nil || a.sessions[ck.Value].Until.Before(time.Now()) {
		w.WriteHeader(401)
		return
	}
	u := a.sessions[ck.Value].User
	if r.URL.Path == "/api/logout" {
		delete(a.sessions, ck.Value)
		respond(w, 200, true)
		return
	}
	s, n, err := a.load()
	if err != nil {
		fail(w, "db")
		return
	}
	switch r.URL.Path {
	case "/api/state":
		vs := []Visit{}
		fs := []Form{}
		events := []Event{}
		if u.Role == "admin" {
			fs = s.Forms
			events = s.Audits
			if len(events) > 100 {
				events = events[len(events)-100:]
			}
		} else {
			for _, v := range s.Visits {
				if u.Role == "patient" {
					if v.Patient != u.ID {
						continue
					}
					v.Orders = nil
					v.Readings = nil
					v.Note = ""
					v.Gestation = ""
					v.FollowUp = ""
				} else if v.Status == "draft" {
					continue
				}
				vs = append(vs, v)
			}
		}
		var registration *PatientRecord
		if u.Role == "patient" {
			own := s.registration(u)
			registration = &own
		}
		respond(w, 200, map[string]any{"Registration": registration, "User": u, "Forms": fs, "Visits": vs, "Audits": events, "Worklist": os.Getenv("MWL_DIR") != ""})
	case "/api/action":
		var x Action
		if json.NewDecoder(r.Body).Decode(&x) != nil {
			fail(w, "invalid")
			return
		}
		id, msg := s.apply(u, x)
		if msg != "" {
			fail(w, msg)
			return
		}
		if a.commit(s, n, u, x.Op, id) != nil {
			fail(w, "conflict")
			return
		}
		if x.Op == "sync" {
			a.export(w, id, x.OrderID, u)
			return
		}
		respond(w, 200, id)
	default:
		w.WriteHeader(404)
	}
}
func main() {
	db, e := openDB()
	if e != nil {
		log.Fatal("cannot open database")
	}
	defer db.Close()
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server := &http.Server{Addr: "127.0.0.1:" + port, Handler: newApp(db), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second}
	log.Printf("clinic on %s demo=%v", server.Addr, demo())
	log.Fatal(server.ListenAndServe())
}
