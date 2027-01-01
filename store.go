package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/mattn/go-sqlite3"
	"os"
	"slices"
	"time"
)

func now() string                       { return time.Now().UTC().Format(time.RFC3339Nano) }
func uid() string                       { return rand.Text() }
func one(s string, vals ...string) bool { return slices.Contains(vals, s) }

type Event struct{ At, Actor, Role, Action, Target string }
type Account struct{ ID, Role, Contact string }
type State struct {
	Profiles map[string]PatientRecord
	Forms    []Form
	Visits   []Visit
	Accounts map[string]Account
	Audits   []Event
}

func openDB() (*sql.DB, error) {
	driver, dsn := "pgx", os.Getenv("DATABASE_URL")
	if dsn == "" {
		driver = "sqlite3"
		dsn = os.Getenv("SQLITE_PATH")
		if dsn == "" {
			dsn = "clinic.db"
		}
	}
	if demo() {
		driver, dsn = "sqlite3", ":memory:"
	}
	db, e := sql.Open(driver, dsn)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec("CREATE TABLE IF NOT EXISTS clinic_state (id INTEGER PRIMARY KEY, rev BIGINT NOT NULL, payload TEXT NOT NULL)")
	if e != nil {
		return nil, e
	}
	s := State{Forms: []Form{seedForm()}, Accounts: map[string]Account{}}
	if demo() {
		seedDemo(&s)
	}
	b, _ := json.Marshal(s)
	_, e = db.Exec("INSERT INTO clinic_state(id,rev,payload) VALUES(1,1,$1) ON CONFLICT(id) DO NOTHING", string(b))
	return db, e
}

// Single-clinic prototype. Optimistic commit includes the audit event.
func (a *App) load() (State, int, error) {
	var s State
	var raw string
	var n int
	err := a.db.QueryRow("SELECT payload, rev FROM clinic_state WHERE id=1").Scan(&raw, &n)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &s)
	}
	return s, n, err
}
func (a *App) commit(s State, n int, u Account, op, id string) error {
	s.Audits = append(s.Audits, Event{now(), u.ID, u.Role, op, id})
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	r, e := a.db.Exec("UPDATE clinic_state SET payload=$1,rev=rev+1 WHERE id=1 AND rev=$2", string(b), n)
	if e != nil {
		return e
	}
	if count, _ := r.RowsAffected(); count != 1 {
		return errors.New("conflict")
	}
	return nil
}
