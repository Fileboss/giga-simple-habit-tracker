package main

import (
	"database/sql"
	"testing"
)

func (h *harness) review(at string) (r YearReview) {
	h.t.Helper()
	h.tx(func(tx *sql.Tx) (err error) { r, err = yearReview(tx, d(at)); return err })
	return r
}

func TestReviewCountsWholeDays(t *testing.T) {
	h := newHarness(t)
	meal := func(day, slot string, tags ...string) {
		h.save(EntryInput{Kind: kindMeal, Day: d(day), Slot: slot, Menu: "x", Calories: ptr(600), Tags: tags})
	}
	for _, day := range []string{"2026-12-10", "2026-12-11"} { // two vegetarian days in a row
		meal(day, "lunch", "Vegetarian")
		meal(day, "dinner", "Vegetarian", "Vegan")
	}
	meal("2026-12-14", "lunch", "Vegetarian") // one meal says nothing about the day
	meal("2026-12-15", "lunch", "Vegetarian")
	meal("2026-12-15", "dinner") // not that one
	meal("2026-12-31", "breakfast", "Vegetarian")
	meal("2026-12-31", "lunch", "Vegetarian") // today is not over
	r := h.review("2026-06-01").Review
	v := r.Tags[0]
	if v.WholeDays != 2 || v.SomeDays != 5 || v.Meals != 8 || *v.AverageCalories != 600 || *v.Run != (Run{2, d("2026-12-10")}) {
		t.Errorf("vegetarian: %+v %+v", v, v.Run)
	}
	if v := r.Tags[1]; v.WholeDays != 0 || v.SomeDays != 2 || v.Run != nil {
		t.Errorf("vegan: %+v", v)
	}
	if r.FullMealDays != 3 || r.CountedDays != 3 || *r.AverageCalories != 1200 || r.DifferentMenus != 1 || r.TopMenus[0].Meals != 9 {
		t.Errorf("%+v", r)
	}
}

func TestReviewOfTitlesAndRecords(t *testing.T) {
	h := newHarness(t)
	h.session("2025-12-30", 3, "Dune", 500) // another year
	h.session("2026-01-05", 3, "Dune", 60)  // a Monday
	h.session("2026-01-06", 3, "Sapiens", 90)
	h.session("2026-01-07", 3, "Sapiens", 30)
	h.session("2026-02-01", 5, "Zelda", 100)
	h.session("2026-02-01", 5, "Tetris", 0)
	x := h.review("2026-03-01")
	r := x.Review
	if x.Previous != nil {
		t.Error("compared with a year that has only two days")
	}
	if r.Sessions != 5 || r.Minutes != 280 || r.ActiveDays != 4 || r.Titles != 4 || r.Days != 365 || r.LoggedDays != 4 {
		t.Errorf("%+v", r)
	}
	books := r.Activities[0]
	if books.Name != "Reading" || books.Titles != 2 || books.NewTitles != 1 || books.Average != 60 || books.Top.Name != "Sapiens" || books.Top.Minutes != 120 || books.Run.Days != 3 {
		t.Errorf("books: %+v", books)
	}
	if games := r.Activities[1]; games.Titles != 2 || games.Untimed != 1 || games.Minutes != 100 || games.Average != 100 {
		t.Errorf("games: %+v", games)
	}
	if len(r.TopTitles) != 3 || r.TopTitles[0].Name != "Sapiens" || r.BusiestDay.Day != d("2026-02-01") || r.BusiestMonth.Minutes != 180 || r.LongestSession.Subject != "Zelda" {
		t.Errorf("records: %+v", r)
	}
	if r.WeekdayMinutes[0] != 1 || r.WeekdayMinutes[4] != 0 { // 60 min over 52 Mondays
		t.Errorf("weekdays: %v", r.WeekdayMinutes)
	}
}

func TestReviewComparesTheSameDates(t *testing.T) {
	h := newHarness(t)
	setClock(t, "2026-06-15T12:00")
	h.session("2025-01-10", 1, "Running", 10)
	h.session("2025-06-15", 1, "Running", 20)
	h.session("2025-06-16", 1, "Running", 40) // later in the year than today
	h.session("2026-06-01", 1, "Running", 50)
	if r := h.review("2026-06-15"); !r.Current || r.Review.Minutes != 50 || r.Previous == nil || r.Previous.Minutes != 30 || r.Previous.Days != r.Review.Days {
		t.Errorf("%+v", r)
	}
	if r := h.review("2025-06-15"); r.Review.Minutes != 70 || r.Previous != nil {
		t.Errorf("%+v", r)
	}
}

func TestReviewUsualTimes(t *testing.T) {
	h := newHarness(t)
	for i, at := range []string{"23:30", "00:30", "23:50", "00:10", "00:00"} {
		h.save(EntryInput{Kind: kindMeal, Day: d("2026-12-01") + Day(i), Slot: "dinner", Menu: "x", Time: at})
	}
	if s := h.review("2026-12-31").Review.Slots; len(s) != 1 || s[0].UsualTime != "00:00" || s[0].AverageCalories != nil {
		t.Errorf("around midnight: %+v", s)
	}
}

func TestReviewOfAnEmptyJournal(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/api/review", "/api/review?at=2020-01-01"} {
		r := call[map[string]any](h, "GET", path, nil)["review"].(map[string]any)
		for _, list := range []string{"activities", "most_time_spent_on", "most_frequent_menus", "slots", "tags"} {
			if r[list] == nil {
				t.Errorf("%s: %s is null", path, list)
			}
		}
	}
}
