package main

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFirstActivities(t *testing.T) {
	h := newHarness(t)
	as, err := activities(h.db)
	if err != nil || len(as) != 5 || as[0].Name != "Sport" || as[4].Name != "Video games" || as[4].Color != 4 {
		t.Fatalf("%+v %v", as, err)
	}
}

func TestSubjectsIgnoreCaseAndAccents(t *testing.T) {
	h := newHarness(t)
	h.session("2026-12-30", 1, "Vélo", 60)
	for _, same := range []string{"velo", " VÉLO ", "Ve\u0301lo"} {
		if e := h.session("2026-12-30", 1, same, 60); e.Subject != "Vélo" {
			t.Errorf("%q became %q", same, e.Subject)
		}
	}
	h.session("2026-12-30", 2, "Vélo", 5) // another activity, another subject
	as, _ := activities(h.db)
	if len(as[0].Subjects) != 1 || as[0].Subjects[0].Sessions != 4 || len(as[1].Subjects) != 1 {
		t.Errorf("%+v", as)
	}
}

func TestSubjectTotalsAndSearch(t *testing.T) {
	h := newHarness(t)
	h.session("2026-03-02", 5, "Age of Empires II", 200)
	h.session("2026-12-30", 5, "age of empires ii", 72)
	h.session("2026-12-31", 5, "Age of Empires II", 0)
	trashed := h.session("2026-12-31", 5, "Age of Empires II", 500)
	h.tx(func(tx *sql.Tx) error { _, err := deleteEntry(tx, trashed.ID); return err })
	h.session("2026-12-31", 4, "Amélie", 120)
	as, _ := activities(h.db)
	s := as[4].Subjects[0]
	if s.Sessions != 3 || s.Minutes != 272 || s.Untimed != 1 || *s.FirstDay != d("2026-03-02") || *s.LastDay != d("2026-12-31") {
		t.Errorf("%+v", s)
	}
	for search, want := range map[string]bool{"": true, "age empire": true, "EMPIRES age": true, "age of mythology": false} {
		if s.matches(search) != want {
			t.Errorf("%q: %v", search, !want)
		}
	}
	if !as[3].Subjects[0].matches("amelie") {
		t.Error("accents count")
	}
}

func TestRenamingASubjectMerges(t *testing.T) {
	h := newHarness(t)
	h.session("2026-12-29", 1, "Running", 30)
	e := h.session("2026-12-30", 1, "Footing", 40)
	trashed := h.session("2026-12-30", 1, "Footing", 50)
	h.tx(func(tx *sql.Tx) error { _, err := deleteEntry(tx, trashed.ID); return err })
	as, _ := activities(h.db)
	var id int64
	for _, s := range as[0].Subjects {
		if s.Name == "Footing" {
			id = s.ID
		}
	}
	h.tx(func(tx *sql.Tx) error { return renameSubject(tx, id, "Jogging") })
	if e, _ := entryByID(h.db, e.ID); e.Subject != "Jogging" {
		t.Errorf("renamed: %+v", e)
	}
	h.tx(func(tx *sql.Tx) error { return renameSubject(tx, id, "running") })
	for _, id := range []int64{e.ID, trashed.ID} {
		if e, _ := entryByID(h.db, id); e.Subject != "Running" {
			t.Errorf("merged: %+v", e)
		}
	}
}

func TestEntriesRefused(t *testing.T) {
	h := newHarness(t)
	session := EntryInput{Kind: kindSession, Day: today(), ActivityID: 1}
	meal := EntryInput{Kind: kindMeal, Day: today(), Slot: "lunch", Menu: "pasta"}
	for name, c := range map[string]struct {
		in   EntryInput
		edit func(*EntryInput)
	}{
		"future":          {session, func(e *EntryInput) { e.Day++ }},
		"bad time":        {session, func(e *EntryInput) { e.Time = "25:00" }},
		"no duration":     {session, func(e *EntryInput) { e.Minutes = ptr(0) }},
		"two days long":   {session, func(e *EntryInput) { e.Minutes = ptr(2880) }},
		"no activity":     {session, func(e *EntryInput) { e.ActivityID = 99 }},
		"long subject":    {session, func(e *EntryInput) { e.Subject = strings.Repeat("a", 81) }},
		"unknown slot":    {meal, func(e *EntryInput) { e.Slot = "brunch" }},
		"no menu":         {meal, func(e *EntryInput) { e.Menu = "  " }},
		"minus calories":  {meal, func(e *EntryInput) { e.Calories = ptr(-1) }},
		"neither of them": {meal, func(e *EntryInput) { e.Kind = "" }},
	} {
		c.edit(&c.in)
		err := withTx(h.db, func(tx *sql.Tx) error { _, _, err := saveEntry(tx, 0, c.in, "web"); return err })
		if inv := (invalidError{}); !errors.As(err, &inv) && !errors.Is(err, errNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Refused writes leave nothing behind, not even a subject.
	as, _ := activities(h.db)
	if len(as[0].Subjects) != 0 {
		t.Errorf("%+v", as[0].Subjects)
	}
}

func TestASessionCanBecomeAMeal(t *testing.T) {
	h := newHarness(t)
	e := h.session("2026-12-30", 1, "Running", 30)
	in := e.input()
	in.Kind, in.Slot, in.Menu, in.Calories = kindMeal, "dinner", "soup", ptr(300)
	h.tx(func(tx *sql.Tx) (err error) { e, _, err = saveEntry(tx, e.ID, in, "web"); return err })
	if e.Kind != kindMeal || e.Activity != "" || e.Subject != "" || e.Minutes != nil || *e.Calories != 300 {
		t.Errorf("%+v", e)
	}
}

func TestArchivedActivity(t *testing.T) {
	h := newHarness(t)
	e := h.session("2026-12-30", 1, "Running", 30)
	h.tx(func(tx *sql.Tx) error { return updateActivity(tx, 1, activityPatch{Archived: ptr(true)}) })
	if err := withTx(h.db, func(tx *sql.Tx) error { _, _, err := saveEntry(tx, 0, e.input(), "web"); return err }); err == nil {
		t.Error("new session accepted")
	}
	h.tx(func(tx *sql.Tx) error { _, _, err := saveEntry(tx, e.ID, e.input(), "web"); return err }) // its past stays editable
	if err := withTx(h.db, func(tx *sql.Tx) error { return deleteActivity(tx, 1) }); err == nil {
		t.Error("activity with entries deleted")
	}
	h.tx(func(tx *sql.Tx) error { return deleteActivity(tx, 2) })
}

func TestTrash(t *testing.T) {
	h := newHarness(t)
	e := h.session("2026-12-30", 1, "Running", 30)
	h.tx(func(tx *sql.Tx) error { _, err := deleteEntry(tx, e.ID); return err })
	if err := withTx(h.db, func(tx *sql.Tx) error { _, _, err := saveEntry(tx, e.ID, e.input(), "web"); return err }); !errors.Is(err, errNotFound) {
		t.Errorf("a deleted entry was edited: %v", err)
	}
	h.tx(func(tx *sql.Tx) error { _, err := restoreEntry(tx, e.ID); return err })
	h.tx(func(tx *sql.Tx) error { _, err := deleteEntry(tx, e.ID); return err })
	start := now()
	now = func() time.Time { return start.AddDate(0, 0, 29) }
	h.tx(emptyTrash)
	if _, err := entryByID(h.db, e.ID); err != nil {
		t.Errorf("gone after 29 days: %v", err)
	}
	now = func() time.Time { return start.AddDate(0, 0, 31) }
	h.tx(emptyTrash)
	if _, err := entryByID(h.db, e.ID); !errors.Is(err, errNotFound) {
		t.Errorf("still there after 31 days: %v", err)
	}
	if as, _ := activities(h.db); len(as[0].Subjects) != 0 {
		t.Errorf("unused subject kept: %+v", as[0].Subjects)
	}
}

func TestOrderWithinADay(t *testing.T) {
	h := newHarness(t)
	var want []string
	for _, e := range []struct{ slot, time, menu string }{{"breakfast", "08:00", "a"}, {"lunch", "", "b"}, {"dinner", "20:00", "c"}, {"snack", "10:00", "d"}, {"snack", "01:00", "e"}} {
		want = append(want, e.menu)
		h.save(EntryInput{Kind: kindMeal, Day: d("2026-12-30"), Slot: e.slot, Time: e.time, Menu: e.menu})
	}
	h.session("2026-12-30", 1, "", 10)
	es, err := entries(h.db, entryFilter{From: d("2026-12-30"), To: d("2026-12-30")})
	if err != nil || es[0].Kind != kindSession {
		t.Fatal(es, err)
	}
	var got []string
	for _, e := range es[1:] {
		got = append(got, e.Menu)
	}
	if strings.Join(got, "") != strings.Join(want, "") {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestTags(t *testing.T) {
	h := newHarness(t)
	in := EntryInput{Kind: kindMeal, Day: d("2026-12-30"), Slot: "lunch", Menu: "dahl", Tags: []string{"vegan", "VEGETARIAN", "Vegan"}}
	e := h.save(in)
	if len(e.Tags) != 2 || e.Tags[0] != "Vegetarian" || e.Tags[1] != "Vegan" {
		t.Fatalf("%+v", e.Tags)
	}
	h.meal("2026-12-30", "dinner", 500)
	in.Tags = []string{"Tasty"}
	err := withTx(h.db, func(tx *sql.Tx) error { _, _, err := saveEntry(tx, 0, in, "agent"); return err })
	if err == nil || !strings.Contains(err.Error(), "Vegetarian, Vegan, Healthy, Restaurant") {
		t.Errorf("unknown tag: %v", err)
	}

	stats := func() map[string]int {
		l, err := tagStats(h.db, d("2026-12-28"), d("2027-01-03"))
		if err != nil || len(l) == 0 {
			t.Fatal(l, err)
		}
		out := map[string]int{}
		for _, s := range l {
			out[s.Name] = s.Meals
		}
		return out
	}
	if s := stats(); s["Vegan"] != 1 || s["Healthy"] != 0 || len(s) != 4 {
		t.Errorf("%v", s)
	}
	h.tx(func(tx *sql.Tx) error {
		extra, err := createTag(tx, "Spicy", "")
		if extra.Color != 1 { // the first one no other tag uses
			t.Errorf("color: %+v", extra)
		}
		return errors.Join(err, updateTag(tx, extra.ID, tagPatch{Color: ptr(7)}), deleteTag(tx, extra.ID))
	})
	if err := withTx(h.db, func(tx *sql.Tx) error { return updateTag(tx, 1, tagPatch{Color: ptr(8)}) }); err == nil {
		t.Error("unknown color accepted")
	}
	h.tx(func(tx *sql.Tx) error { return updateTag(tx, 2, tagPatch{Name: ptr("Plant-based")}) })
	if err := withTx(h.db, func(tx *sql.Tx) error { return updateTag(tx, 2, tagPatch{Name: ptr("healthy")}) }); err == nil {
		t.Error("two tags with the same name")
	}
	if e, _ := entryByID(h.db, e.ID); e.Tags[1] != "Plant-based" {
		t.Errorf("renamed: %v", e.Tags)
	}
	h.tx(func(tx *sql.Tx) error { _, err := deleteEntry(tx, e.ID); return err })
	if s := stats(); s["Plant-based"] != 0 {
		t.Errorf("a deleted meal still counts: %v", s)
	}
	h.tx(func(tx *sql.Tx) error { _, err := restoreEntry(tx, e.ID); return err })
	h.tx(func(tx *sql.Tx) error { return deleteTag(tx, 2) })
	if e, _ := entryByID(h.db, e.ID); len(e.Tags) != 1 || e.Menu != "dahl" {
		t.Errorf("tag deleted: %+v", e)
	}
	// A meal turned into a session loses its tags.
	in = e.input()
	in.Kind, in.ActivityID = kindSession, 1
	h.tx(func(tx *sql.Tx) (err error) { e, _, err = saveEntry(tx, e.ID, in, "web"); return err })
	if len(e.Tags) != 0 {
		t.Errorf("session: %v", e.Tags)
	}
}

// A database of the first version gets the tags and keeps its entries.
func TestMigrationFromTheFirstVersion(t *testing.T) {
	h := newHarness(t)
	h.meal("2026-12-30", "lunch", 500)
	for _, q := range []string{`DROP TABLE entry_tags`, `DROP TABLE tags`, `ALTER TABLE activities DROP COLUMN counts`, `PRAGMA user_version = 1`} {
		if _, err := h.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(h.db); err != nil {
		t.Fatal(err)
	}
	ts, err := tags(h.db)
	as, _ := activities(h.db)
	if e, _ := entryByID(h.db, 1); err != nil || len(ts) != 4 || ts[3].WholeDays || len(as) != 5 || as[2].Counts != "books" || e.Menu != "pasta" {
		t.Errorf("%v %v %v %v", ts, as, e, err)
	}
}
