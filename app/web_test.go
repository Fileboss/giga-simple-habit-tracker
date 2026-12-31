package main

import (
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWithoutSession(t *testing.T) {
	h := newHarness(t)
	h.cookie = "wrong"
	for _, p := range []string{"/api/state", "/api/stats", "/api/days?from=2026-01-01&to=2026-12-31", "/api/entries?trash=1", "/api/export"} {
		h.refused(h.request("GET", p, nil), http.StatusUnauthorized)
	}
	h.refused(h.request("POST", "/api/token", nil), http.StatusUnauthorized)
	if w := h.do(h.request("GET", "/", nil)); w.Header().Get("Location") != "/login" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
}

func TestCrossSiteWritesAreRefused(t *testing.T) {
	h := newHarness(t)
	for name, change := range map[string]func(*http.Request){
		"other origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.test") },
		"no origin":    func(r *http.Request) { r.Header.Del("Origin") },
		"cross-site":   func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"no token":     func(r *http.Request) { r.Header.Del("X-CSRF-Token") },
	} {
		for _, path := range []string{"/api/token", "/api/password", "/api/logout"} {
			r := h.request("POST", path, map[string]string{})
			change(r)
			t.Log(name, path)
			h.refused(r, http.StatusForbidden)
		}
	}
}

func TestSessionsExpire(t *testing.T) {
	h := newHarness(t)
	start := now()
	now = func() time.Time { return start.AddDate(0, 0, 89) }
	call[any](h, "GET", "/api/state", nil)
	now = func() time.Time { return start.AddDate(0, 0, 170) } // renewed on day 89
	call[any](h, "GET", "/api/state", nil)
	now = func() time.Time { return start.AddDate(0, 0, 181) } // but never past 180 days
	h.refused(h.request("GET", "/api/state", nil), http.StatusUnauthorized)
}

var csrfField = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// submit opens a form page and sends it, as a browser without a session.
func (h *harness) submit(path, password string) *httptest.ResponseRecorder {
	h.t.Helper()
	h.cookie = ""
	page := h.do(h.request("GET", path, nil))
	found := csrfField.FindStringSubmatch(page.Body.String())
	if found == nil {
		h.t.Fatalf("no form at %s: %d", path, page.Code)
	}
	r := h.request("POST", path, url.Values{"csrf": {found[1]}, "password": {password}})
	for _, c := range page.Result().Cookies() {
		r.AddCookie(c)
	}
	return h.do(r)
}

func TestLogin(t *testing.T) {
	h := newHarness(t)
	if w := h.submit("/login", "wrong"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
	w := h.submit("/login", testPassword)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("right password: %d", w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie && c.MaxAge > 0 {
			if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Errorf("cookie: %+v", c)
			}
			h.cookie = c.Value
		}
	}
	call[any](h, "GET", "/api/state", nil)
}

func TestLoginBlocksTheAddress(t *testing.T) {
	h := newHarness(t)
	for range ipRule.threshold {
		h.submit("/login", "wrong")
	}
	if w := h.submit("/login", testPassword); w.Code != http.StatusUnauthorized {
		t.Errorf("blocked address let in: %d", w.Code)
	}
	start := now()
	now = func() time.Time { return start.Add(time.Minute) }
	if w := h.submit("/login", testPassword); w.Code != http.StatusSeeOther {
		t.Errorf("still blocked after a minute: %d", w.Code)
	}
}

func TestSetup(t *testing.T) {
	h := newHarness(t)
	h.db.Exec(`DELETE FROM settings`)
	link := "/setup/" + h.app.setupToken
	if w := h.do(h.request("GET", "/setup/guess", nil)); w.Header().Get("Location") != "/login" {
		t.Errorf("wrong link: %d", w.Code)
	}
	if w := h.submit("/login", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("signed in without a password: %d", w.Code)
	}
	if w := h.submit(link, "short"); w.Code != http.StatusBadRequest {
		t.Errorf("short password: %d", w.Code)
	}
	if w := h.submit(link, testPassword); w.Code != http.StatusSeeOther {
		t.Fatalf("setup: %d", w.Code)
	}
	if w := h.do(h.request("GET", link, nil)); w.Header().Get("Location") != "/login" {
		t.Errorf("link still works: %d", w.Code)
	}
}

func TestChangingThePassword(t *testing.T) {
	h := newHarness(t)
	const next = "another-long-passphrase"
	h.refused(h.request("POST", "/api/password", map[string]string{"current": "wrong", "new": next}), http.StatusBadRequest)
	call[any](h, "POST", "/api/password", map[string]string{"current": testPassword, "new": next})
	h.refused(h.request("GET", "/api/state", nil), http.StatusUnauthorized)
	if w := h.submit("/login", next); w.Code != http.StatusSeeOther {
		t.Errorf("new password: %d", w.Code)
	}
}

func TestEntriesThroughTheAPI(t *testing.T) {
	h := newHarness(t)
	e := call[Entry](h, "POST", "/api/entries", map[string]any{"kind": "session", "day": "2026-12-30", "activity_id": 1, "subject": "Running", "minutes": 40})
	e = call[Entry](h, "PUT", "/api/entries/1", map[string]any{"kind": "session", "day": "2026-12-29", "activity_id": 1, "subject": "Climbing", "minutes": nil})
	if e.Day != d("2026-12-29") || e.Subject != "Climbing" || e.Minutes != nil {
		t.Errorf("%+v", e)
	}
	call[any](h, "DELETE", "/api/entries/1", nil)
	h.refused(h.request("DELETE", "/api/entries/1", nil), http.StatusNotFound)
	if l := call[[]Entry](h, "GET", "/api/entries?trash=1", nil); len(l) != 1 {
		t.Errorf("trash: %+v", l)
	}
	call[any](h, "POST", "/api/entries/1/restore", nil)
	h.meal("2026-12-29", "lunch", 500)
	days := call[[]daySummary](h, "GET", "/api/days?from=2026-01-01&to=2026-12-31", nil)
	if len(days) != 1 || len(days[0].Sessions) != 1 || days[0].Calories != 500 || days[0].Counted {
		t.Errorf("days: %+v", days)
	}
	h.refused(h.request("POST", "/api/entries", map[string]any{"kind": "session", "day": "2026-02-30", "activity_id": 1}), http.StatusBadRequest)
	h.refused(h.request("POST", "/api/entries", map[string]any{"surprise": 1}), http.StatusBadRequest)
	h.refused(h.request("GET", "/api/entries?from=2000-01-01&to=2026-12-31", nil), http.StatusBadRequest)
	if x := call[struct{ Entries []Entry }](h, "GET", "/api/export", nil); len(x.Entries) != 2 {
		t.Errorf("export: %+v", x)
	}
}

func TestStatsPages(t *testing.T) {
	h := newHarness(t)
	// An empty journal, then one with a little of everything: no page may fail or return null lists.
	for range 2 {
		for _, p := range []string{"week", "month", "year"} {
			for _, at := range []string{"", "&at=2024-02-29", "&at=2030-01-01"} {
				for _, path := range []string{"/api/stats", "/api/stats/meals", "/api/stats/activities/1"} {
					w := h.do(h.request("GET", path+"?period="+p+at, nil))
					if w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"subjects":null`) || strings.Contains(w.Body.String(), `"activities":null`) {
						t.Errorf("%s %s%s: %d %s", path, p, at, w.Code, w.Body)
					}
				}
			}
		}
		h.session("2026-12-30", 1, "", 0)
		h.meal("2026-12-30", "lunch", 600)
	}
	h.refused(h.request("GET", "/api/stats?period=decade", nil), http.StatusBadRequest)
	h.refused(h.request("GET", "/api/stats/activities/99", nil), http.StatusNotFound)
	h.refused(h.request("GET", "/api/stats/subjects/99", nil), http.StatusNotFound)
	dune := h.session("2026-10-15", 3, "Dune", 90)
	var subject int64
	h.db.QueryRow(`SELECT subject_id FROM entries WHERE id = ?`, dune.ID).Scan(&subject)
	s := call[struct {
		Subject Subject      `json:"subject"`
		Trend   []TrendPoint `json:"trend"`
	}](h, "GET", fmt.Sprint("/api/stats/subjects/", subject), nil)
	if s.Subject.Minutes != 90 || len(s.Trend) != 12 || s.Trend[11].Minutes != 90 || s.Trend[11].From != d("2026-10-01") {
		t.Errorf("subject: %+v", s)
	}
}

func TestClientIP(t *testing.T) {
	for _, c := range []struct{ remote, xff, want string }{
		{"127.0.0.1:1", "", "127.0.0.1"},
		{"127.0.0.1:1", "6.6.6.6, 1.2.3.4", "1.2.3.4"},
		{"9.9.9.9:1", "1.2.3.4", "9.9.9.9"},
		{"127.0.0.1:1", "nonsense", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header.Set("X-Forwarded-For", c.xff)
		if got := clientIP(r, []string{"127.0.0.1"}); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
	if ipKey("2001:db8::1") != ipKey("2001:db8::2") || ipKey("2001:db8::1") == ipKey("2001:db8:0:1::1") {
		t.Error("IPv6 addresses are not grouped by /64")
	}
}

func TestCheckOrigin(t *testing.T) {
	for origin, ok := range map[string]bool{
		"https://journal.example.com": true, "http://localhost:5260": true, "http://192.168.1.10:5260": false,
		"": false, "journal.example.com": false, "https://a.test/path": false, "http://localhost.evil.test": false,
	} {
		if err := checkOrigin(config{Origin: origin}); (err == nil) != ok {
			t.Errorf("%q: %v", origin, err)
		}
	}
	if err := checkOrigin(config{Origin: "http://192.168.1.10:5260", InsecureHTTP: true}); err != nil {
		t.Error(err)
	}
}

func TestBackup(t *testing.T) {
	h := newHarness(t)
	h.session("2026-12-30", 1, "Running", 30)
	var src string
	h.db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&src)
	dest := filepath.Join(t.TempDir(), "copy.db")
	var out bytes.Buffer
	if err := backup(src, dest, &out); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dest); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
	db, err := openDB(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if e, err := entryByID(db, 1); err != nil || e.Subject != "Running" {
		t.Errorf("%+v %v", e, err)
	}
	if err := backup(src, dest, &out); err == nil {
		t.Error("existing backup overwritten")
	}
	if err := backup(filepath.Join(t.TempDir(), "none.db"), "", &out); err == nil {
		t.Error("backup of a database that does not exist")
	}
}

func TestPasswordCommand(t *testing.T) {
	h := newHarness(t)
	var out bytes.Buffer
	if err := passwordCommand(h.db, strings.NewReader("typed-by-the-owner\n"), &out, true); err != nil {
		t.Fatal(err)
	}
	h.refused(h.request("GET", "/api/state", nil), http.StatusUnauthorized)
	if w := h.submit("/login", "typed-by-the-owner"); w.Code != http.StatusSeeOther {
		t.Errorf("%d", w.Code)
	}
	if err := passwordCommand(h.db, nil, &out, false); err != nil || !strings.Contains(out.String(), "New password: ") {
		t.Errorf("%v %s", err, &out)
	}
}

// Both languages have the same keys, with the same placeholders, and app.js uses only existing ones.
func TestMessages(t *testing.T) {
	marks := regexp.MustCompile(`%[a-z]|\{\w+\}|\|`)
	for k, en := range messages["en"] {
		fr, ok := messages["fr"][k]
		if !ok {
			t.Errorf("fr: missing %s", k)
		} else if a, b := marks.FindAllString(en, -1), marks.FindAllString(fr, -1); !slices.Equal(a, b) {
			t.Errorf("%s: %v in English, %v in French", k, a, b)
		}
	}
	if a, b := len(messages["en"]), len(messages["fr"]); a != b {
		t.Errorf("%d English messages, %d French ones", a, b)
	}
	js, err := os.ReadFile("web/static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	for _, k := range regexp.MustCompile(`\b(?:m|byPeriod)\('(\w+)'`).FindAllStringSubmatch(src, -1) {
		if messages["en"]["js."+k[1]] == "" {
			t.Errorf("app.js uses an unknown message: %s", k[1])
		}
	}
	for _, k := range slices.Sorted(maps.Keys(messages["en"])) {
		if name, ok := strings.CutPrefix(k, "js."); ok && !regexp.MustCompile(`['.]`+name+`\b`).MatchString(src) && !slices.Contains(slots, name) {
			t.Errorf("message never used: %s", k)
		}
	}
}

func TestNoInlineStyle(t *testing.T) {
	js, _ := os.ReadFile("web/static/app.js")
	if strings.Contains(string(js), " style=") {
		t.Error("the content security policy blocks style attributes: use data-s")
	}
}
