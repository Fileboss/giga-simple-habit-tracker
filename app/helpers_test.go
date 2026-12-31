package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testOrigin   = "https://journal.test"
	testPassword = "correct-horse-battery-staple"
)

type harness struct {
	t      *testing.T
	app    *App
	db     *sql.DB
	h      http.Handler
	cookie string
	csrf   string
}

// newHarness: an empty journal on Thursday 31 December 2026 at noon, with a signed-in owner.
func newHarness(t *testing.T) *harness {
	t.Helper()
	setClock(t, "2026-12-31T12:00")
	db, err := openDB(filepath.Join(t.TempDir(), "habits.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	app := newApp(config{Origin: testOrigin, TrustedProxies: []string{"127.0.0.1"}}, db)
	app.loginMin = 0
	h := &harness{t: t, app: app, db: db, h: app.routes()}
	h.tx(func(tx *sql.Tx) error { return setPassword(tx, testPassword) })
	token, s, err := createSession(db)
	if err != nil {
		t.Fatal(err)
	}
	h.cookie, h.csrf = token, s.CSRF
	return h
}

func setClock(t *testing.T, local string) {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02T15:04", local, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return at }
	t.Cleanup(func() { now = time.Now })
}

func (h *harness) tx(fn func(tx *sql.Tx) error) {
	h.t.Helper()
	if err := withTx(h.db, fn); err != nil {
		h.t.Fatal(err)
	}
}

func d(s string) Day {
	v, err := parseDay(s)
	if err != nil {
		panic(err)
	}
	return v
}

func ptr[T any](v T) *T { return &v }

func (h *harness) session(day string, activity int64, subject string, minutes int) Entry {
	h.t.Helper()
	in := EntryInput{Kind: kindSession, Day: d(day), ActivityID: activity, Subject: subject}
	if minutes > 0 {
		in.Minutes = &minutes
	}
	return h.save(in)
}

func (h *harness) meal(day, slot string, calories int) Entry {
	h.t.Helper()
	in := EntryInput{Kind: kindMeal, Day: d(day), Slot: slot, Menu: "pasta"}
	if calories > 0 {
		in.Calories = &calories
	}
	return h.save(in)
}

func (h *harness) save(in EntryInput) (e Entry) {
	h.t.Helper()
	h.tx(func(tx *sql.Tx) (err error) { e, _, err = saveEntry(tx, 0, in, "web"); return err })
	return e
}

func (h *harness) ledger() (l *ledger) {
	h.t.Helper()
	h.tx(func(tx *sql.Tx) (err error) { l, err = loadLedger(tx); return err })
	return l
}

// request builds what the owner's browser would send.
func (h *harness) request(method, path string, body any) *http.Request {
	var r io.Reader
	ctype := "application/json"
	switch b := body.(type) {
	case nil:
	case url.Values:
		r, ctype = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	default:
		j, err := json.Marshal(b)
		if err != nil {
			h.t.Fatal(err)
		}
		r = bytes.NewReader(j)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("X-CSRF-Token", h.csrf)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: h.cookie})
	return req
}

func (h *harness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, req)
	return w
}

// call sends a request that must succeed and returns its JSON.
func call[T any](h *harness, method, path string, body any) (out T) {
	h.t.Helper()
	w := h.do(h.request(method, path, body))
	if w.Code != http.StatusOK {
		h.t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *harness) refused(req *http.Request, status int) {
	h.t.Helper()
	if w := h.do(req); w.Code != status {
		h.t.Fatalf("%s %s: got %d, want %d (%s)", req.Method, req.URL, w.Code, status, w.Body)
	}
}
