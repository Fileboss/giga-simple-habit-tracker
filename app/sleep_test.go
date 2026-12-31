package main

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (h *harness) night(day, bedtime, wakeTime, quality string) Entry {
	h.t.Helper()
	return h.save(EntryInput{Kind: kindNight, Day: d(day), Bedtime: bedtime, WakeTime: wakeTime, Quality: quality})
}

func (h *harness) refusedNight(in EntryInput) string {
	h.t.Helper()
	in.Kind = kindNight
	err := withTx(h.db, func(tx *sql.Tx) error { _, _, err := saveEntry(tx, 0, in, "web"); return err })
	if err == nil {
		h.t.Errorf("accepted: %+v", in)
		return ""
	}
	return err.Error()
}

func TestSleepMinutes(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = paris
	t.Cleanup(func() { time.Local = old })
	for _, c := range []struct {
		day, bed, wake string
		want           int
	}{
		{"2026-12-31", "23:30", "07:30", 480},
		{"2026-12-31", "00:30", "07:30", 420},
		{"2026-12-31", "05:00", "12:15", 435}, // in bed after the 4 a.m. end of the day
		{"2026-12-31", "08:00", "15:00", 420}, // night shift
		{"2026-03-29", "23:00", "07:00", 420}, // clocks go forward
		{"2026-10-25", "23:00", "07:00", 540}, // clocks go back
	} {
		if got := sleepMinutes(d(c.day), c.bed, c.wake); got == nil || *got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	if sleepMinutes(d("2026-12-31"), "23:00", "") != nil || sleepMinutes(d("2026-12-31"), "", "07:00") != nil {
		t.Error("a length without both times")
	}
}

func TestSleepAverages(t *testing.T) {
	h := newHarness(t)
	h.night("2026-12-28", "23:30", "07:00", "good")
	h.night("2026-12-29", "00:30", "08:00", "bad") // the average bedtime is midnight, not noon
	h.night("2026-12-30", "", "", "bad")
	h.night("2026-12-31", "00:00", "", "") // no length, but a bedtime
	l := h.ledger()
	s := l.sleepStats(l.rangeOf(Week, l.today))
	if s.Nights != 4 || *s.Average != 450 || s.Bedtime != "00:00" || s.WakeTime != "07:30" || s.Good != 1 || s.Fair != 0 || s.Bad != 2 || s.Usual != nil {
		t.Errorf("%+v", s)
	}
	for _, day := range []string{"2026-12-21", "2026-12-23"} {
		h.night(day, "23:00", "05:00", "average")
	}
	l = h.ledger()
	if s := l.sleepStats(l.rangeOf(Week, l.today)); s.Usual == nil || *s.Usual != 360 {
		t.Errorf("usual: %+v", s)
	}
	if r := h.review("2026-12-31").Review.Sleep; r.Nights != 6 || r.MonthBad[11] != 2 || r.MonthMinutes[0] != nil || *r.MonthMinutes[11] != 405 {
		t.Errorf("review: %+v", r)
	}
	for _, path := range []string{"/api/stats/sleep", "/api/stats/sleep?period=month", "/api/stats/sleep?period=year", "/api/stats"} {
		call[any](h, "GET", path, nil)
	}
	days := call[[]daySummary](h, "GET", "/api/days?from=2026-12-28&to=2026-12-28", nil)
	if len(days) != 1 || days[0].Night == nil || *days[0].Night.Minutes != 450 {
		t.Errorf("%+v", days)
	}
}

func TestNightsRefused(t *testing.T) {
	h := newHarness(t)
	h.refusedNight(EntryInput{Day: today()})
	h.refusedNight(EntryInput{Day: today() + 1, Quality: "good"})
	h.refusedNight(EntryInput{Day: today(), Quality: "great"})
	h.refusedNight(EntryInput{Day: today(), Bedtime: "11pm"})
	h.refusedNight(EntryInput{Day: today(), Bedtime: "08:00", WakeTime: "07:00"}) // 23 hours: swapped
	e := h.night("2026-12-31", "23:00", "07:00", "")
	if msg := h.refusedNight(EntryInput{Day: today(), Quality: "good"}); !strings.Contains(msg, fmt.Sprint("entry ", e.ID)) {
		t.Errorf("second night on the same day: %q", msg)
	}
	// The night itself can be corrected, and one in the trash is not in the way, until it comes back.
	in := e.input()
	in.Quality = "bad"
	h.tx(func(tx *sql.Tx) (err error) { e, _, err = saveEntry(tx, e.ID, in, "web"); return err })
	if e.Quality != "bad" || *e.Minutes != 480 {
		t.Errorf("%+v", e)
	}
	h.tx(func(tx *sql.Tx) error { _, err := deleteEntry(tx, e.ID); return err })
	h.night("2026-12-31", "", "", "good")
	if err := withTx(h.db, func(tx *sql.Tx) error { _, err := restoreEntry(tx, e.ID); return err }); err == nil {
		t.Error("two nights on the same day after a restore")
	}
}

func TestANightCanBecomeSomethingElse(t *testing.T) {
	h := newHarness(t)
	e := h.night("2026-12-30", "23:00", "07:00", "good")
	in := e.input()
	in.Kind, in.Slot, in.Menu = kindMeal, "dinner", "soup"
	h.tx(func(tx *sql.Tx) (err error) { e, _, err = saveEntry(tx, e.ID, in, "web"); return err })
	if e.Bedtime+e.WakeTime+e.Quality != "" || e.Minutes != nil {
		t.Errorf("%+v", e)
	}
	in = e.input()
	in.Kind, in.Time, in.Quality = kindNight, "20:00", "good"
	h.tx(func(tx *sql.Tx) (err error) { e, _, err = saveEntry(tx, e.ID, in, "web"); return err })
	if e.Menu+e.Slot+e.Time != "" {
		t.Errorf("%+v", e)
	}
}

func TestKeptSubjects(t *testing.T) {
	h := newHarness(t)
	names := func() (out []string) {
		as, _ := activities(h.db)
		for _, s := range as[5].Subjects {
			out = append(out, s.Name)
		}
		return out
	}
	h.tx(emptyTrash) // runs every hour
	if n := names(); len(n) != 7 || n[0] != "Bar" {
		t.Errorf("the kinds given at the start are gone: %v", n)
	}
	h.session("2026-12-30", 6, "restaurant", 0)
	if n := names(); len(n) != 7 || n[0] != "Restaurant" {
		t.Errorf("not reused: %v", n)
	}
	as, _ := activities(h.db)
	used, unused := as[5].Subjects[0].ID, as[5].Subjects[1].ID
	h.refused(h.request("DELETE", fmt.Sprint("/api/subjects/", used), nil), 400)
	call[any](h, "DELETE", fmt.Sprint("/api/subjects/", unused), nil)
	call[any](h, "POST", "/api/subjects", map[string]any{"activity_id": 6, "name": "Museum"})
	h.tx(emptyTrash)
	if n := names(); len(n) != 7 || !slices.Contains(n, "Museum") || slices.Contains(n, "Bar") {
		t.Errorf("%v", n)
	}
	// Merging into a subject that would be swept away keeps it too.
	h.session("2026-12-30", 6, "Expo", 0)
	h.tx(func(tx *sql.Tx) error {
		var museum int64
		if err := tx.QueryRow(`SELECT id FROM subjects WHERE name = 'Museum'`).Scan(&museum); err != nil {
			return err
		}
		return renameSubject(tx, museum, "expo")
	})
	h.db.Exec(`DELETE FROM entries`)
	h.tx(emptyTrash)
	if n := names(); !slices.Contains(n, "Expo") {
		t.Errorf("%v", n)
	}
}

// Two symptoms on the same day make one sick day.
func TestSickDays(t *testing.T) {
	h := newHarness(t)
	h.session("2026-12-29", 7, "Flu", 0)
	h.session("2026-12-30", 7, "Flu", 0)
	h.session("2026-12-30", 7, "Migraine", 0)
	l := h.ledger()
	if s := l.activity(Activity{ID: 7, Measure: "days"}, l.rangeOf(Week, l.today)); s.Days != 2 || s.Sessions != 3 || s.Measure != "days" {
		t.Errorf("%+v", s)
	}
	if p := l.trend(7, l.rangeOf(Month, l.today), 1); p[0].Days != 2 {
		t.Errorf("%+v", p)
	}
	x := h.review("2026-12-31").Review.Activities[0]
	if x.Days != 2 || x.MonthDays[11] != 2 || x.MonthSessions[11] != 3 || len(x.Titles) != 2 || x.Titles[0].Days != 2 {
		t.Errorf("%+v", x)
	}
	as, _ := activities(h.db)
	if flu := as[6].Subjects[0]; flu.Name != "Flu" || flu.Days != 2 {
		t.Errorf("%+v", flu)
	}
	h.refused(h.request("PATCH", "/api/activities/7", map[string]any{"measure": "liters"}), 400)
}

// ---------------------------------------------------------------------------
// Databases of earlier versions

// openVersion builds the tables of an earlier version, as its own migrations left them.
func openVersion(t *testing.T, version int, content ...string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	names, _ := fs.Glob(migrationsFS, "migrations/*.sql")
	for _, name := range names[:version] {
		body, _ := migrationsFS.ReadFile(name)
		content = slices.Insert(content, slices.Index(names, name), string(body))
	}
	for _, q := range append(content, fmt.Sprintf("PRAGMA user_version = %d", version)) {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%v in %s", err, q)
		}
	}
	return path
}

// Version 1.0.0, with everything the rebuild of entries could lose.
func TestMigrationFromVersion100(t *testing.T) {
	path := openVersion(t, 4,
		`INSERT INTO activities (id, name, match_key, color, counts) VALUES (1, 'Sport', 'sport', 0, ''), (3, 'Reading', 'reading', 2, 'books'), (9, 'social LIFE', 'social life', 7, '')`,
		`INSERT INTO subjects (id, activity_id, name, match_key) VALUES (4, 1, 'Running', 'running'), (5, 9, 'Pub', 'pub'), (6, 9, 'bar', 'bar')`,
		`INSERT INTO tags (id, name, match_key, meaning, whole_days, color) VALUES (1, 'Vegetarian', 'vegetarian', 'x', 1, 0), (4, 'Restaurant', 'restaurant', 'y', 0, 2)`,
		`INSERT INTO entries (id, kind, day, time, note, activity_id, subject_id, minutes, source, created_at, updated_at) VALUES (10, 'session', '2026-12-30', '18:00', 'rain', 1, 4, 40, 'agent', 5, 6)`,
		`INSERT INTO entries (id, kind, day, slot, menu, calories, breakdown, source, created_at, updated_at, deleted_at) VALUES
			(11, 'meal', '2026-12-30', 'lunch', 'dahl', 650, 'lentils: 650', 'agent', 1, 2, NULL), (12, 'meal', '2026-12-29', 'dinner', 'pizza', NULL, '', 'web', 1, 2, 1798000000000),
			(40, 'meal', '2026-12-01', 'snack', 'purged', NULL, '', 'web', 1, 2, NULL)`,
		`INSERT INTO entry_tags VALUES (11, 1), (11, 4), (12, 4)`,
		`DELETE FROM entries WHERE id = 40`,
	)
	setClock(t, "2026-12-31T12:00")
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if e, err := entryByID(db, 10); err != nil || e.Note != "rain" || e.Subject != "Running" || *e.Minutes != 40 || e.Time != "18:00" || e.Source != "agent" {
		t.Errorf("session: %+v %v", e, err)
	}
	if e, err := entryByID(db, 11); err != nil || len(e.Tags) != 2 || *e.Calories != 650 || e.Breakdown != "lentils: 650" {
		t.Errorf("meal: %+v %v", e, err)
	}
	if e, err := entryByID(db, 12); err != nil || len(e.Tags) != 1 || e.DeletedAt == nil {
		t.Errorf("trash: %+v %v", e, err)
	}
	as, err := activities(db)
	if err != nil || len(as) != 4 || as[2].Name != "social LIFE" || as[2].Color != 7 || as[2].Measure != "time" || len(as[2].Subjects) != 8 || as[3].Name != "Sick days" {
		t.Errorf("an activity of the same name was changed or doubled: %+v %v", as, err)
	}
	err = withTx(db, func(tx *sql.Tx) error {
		e, _, err := saveEntry(tx, 0, EntryInput{Kind: kindNight, Day: today(), Quality: "good"}, "web")
		if e.ID != 41 {
			t.Errorf("number %d given again", e.ID)
		}
		if _, err := tx.Exec(`DELETE FROM entries WHERE id = 11`); err != nil { // the cascade still works
			return err
		}
		var left int
		tx.QueryRow(`SELECT COUNT(*) FROM entry_tags WHERE entry_id = 11`).Scan(&left)
		if left != 0 {
			t.Error("tags of a purged meal are still there")
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
	var problem string
	if err := db.QueryRow(`SELECT "table" FROM pragma_foreign_key_check`).Scan(&problem); err != sql.ErrNoRows {
		t.Errorf("foreign keys: %q %v", problem, err)
	}
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&problem); err != nil || problem != "ok" {
		t.Errorf("integrity: %q %v", problem, err)
	}
}

// Every earlier version, empty, opens and gets what it lacks.
func TestMigrationFromEachVersion(t *testing.T) {
	names, _ := fs.Glob(migrationsFS, "migrations/*.sql")
	for v := range len(names) {
		db, err := openDB(openVersion(t, v))
		if err != nil {
			t.Errorf("from %d: %v", v, err)
			continue
		}
		if as, err := activities(db); err != nil || as[len(as)-1].Name != "Sick days" || as[len(as)-1].Measure != "days" || as[len(as)-2].Measure != "times" {
			t.Errorf("from %d: %+v %v", v, as, err)
		}
		db.Close()
	}
}

func TestAgentLogsANight(t *testing.T) {
	h := newHarness(t)
	s := h.agent()
	r, refusal := use(t, s, "log_night", map[string]any{"bedtime": "23:30", "wake_time": "07:30", "quality": "average", "note": "the cat"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	e := r["entry"].(map[string]any)
	if e["day"] != "2026-12-31" || e["minutes"] != 480.0 {
		t.Errorf("%v", e)
	}
	if _, refusal := use(t, s, "log_night", map[string]any{"quality": "good"}); !strings.Contains(refusal, "already a night") {
		t.Errorf("%q", refusal)
	}
	if r, refusal = use(t, s, "update_entry", map[string]any{"id": e["id"], "wake_time": "", "quality": "bad"}); refusal != "" || r["entry"].(map[string]any)["minutes"] != nil || r["entry"].(map[string]any)["bedtime"] != "23:30" {
		t.Errorf("%v %s", r, refusal)
	}
	for _, args := range []map[string]any{{"id": e["id"], "minutes": 10}, {"id": e["id"], "time": "10:00"}, {"id": e["id"], "menu": "x"}} {
		if _, refusal := use(t, s, "update_entry", args); refusal == "" {
			t.Errorf("accepted: %v", args)
		}
	}
	if r, _ = use(t, s, "get_stats", nil); r["sleep"].(map[string]any)["bad_nights"] != 1.0 {
		t.Errorf("%v", r["sleep"])
	}
}
