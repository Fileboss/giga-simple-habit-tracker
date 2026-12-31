package main

import (
	"database/sql"
	"fmt"
	"testing"
)

func TestToday(t *testing.T) {
	for clock, want := range map[string]string{
		"2026-12-31T12:00": "2026-12-31",
		"2027-01-01T01:00": "2026-12-31", // the evening before
		"2027-01-01T03:59": "2026-12-31",
		"2027-01-01T04:00": "2027-01-01",
	} {
		setClock(t, clock)
		if got := today().String(); got != want {
			t.Errorf("%s: %s, want %s", clock, got, want)
		}
	}
}

func TestPeriods(t *testing.T) {
	for _, c := range []struct {
		p              Period
		at, start, end string
	}{
		{Week, "2026-12-31", "2026-12-28", "2027-01-03"},
		{Week, "2026-12-28", "2026-12-28", "2027-01-03"},
		{Week, "2026-12-27", "2026-12-21", "2026-12-27"},
		{Month, "2028-02-10", "2028-02-01", "2028-02-29"},
		{Year, "2026-07-14", "2026-01-01", "2026-12-31"},
	} {
		if s := c.p.start(d(c.at)); s != d(c.start) || c.p.end(s) != d(c.end) {
			t.Errorf("%s of %s: %s to %s", c.p, c.at, s, c.p.end(s))
		}
	}
}

func TestSameStage(t *testing.T) {
	for _, c := range []struct {
		p                          Period
		from, through, other, want string
	}{
		{Week, "2026-12-28", "2026-12-31", "2026-12-21", "2026-12-24"},
		{Month, "2026-03-01", "2026-03-10", "2026-02-01", "2026-02-10"},
		{Month, "2026-03-01", "2026-03-30", "2026-02-01", "2026-02-28"}, // no 30 February
		{Month, "2026-02-01", "2026-02-28", "2026-01-01", "2026-01-31"}, // whole month, whole month
		{Year, "2028-01-01", "2028-03-01", "2027-01-01", "2027-03-01"},  // despite the leap day
		{Year, "2028-01-01", "2028-02-29", "2027-01-01", "2027-02-28"},
	} {
		if got := c.p.sameStage(d(c.from), d(c.through), d(c.other)); got != d(c.want) {
			t.Errorf("%s through %s in %s: %s, want %s", c.p, c.through, c.other, got, c.want)
		}
	}
}

func TestUsualPaceComparesTheSameDays(t *testing.T) {
	h := newHarness(t)
	// Four earlier weeks: 60 min on Monday, 100 on Saturday. This week: 30 on Monday.
	for _, w := range []string{"2026-11-30", "2026-12-07", "2026-12-14", "2026-12-21"} {
		h.session(w, 1, "Running", 60)
		h.session((d(w) + 5).String(), 1, "Climbing", 100)
	}
	h.session("2026-12-28", 1, "Running", 30)
	l := h.ledger()
	s := l.activity(Activity{ID: 1}, l.rangeOf(Week, l.today))
	if s.Sessions != 1 || s.Minutes != 30 || *s.DaysSince != 3 {
		t.Errorf("week: %+v", s)
	}
	if u := s.Usual; u == nil || *u != (Usual{Sessions: 1, Days: 1, Minutes: 60, Periods: 4}) {
		t.Errorf("at this stage: %+v, want Mondays only", u)
	}
	if u := s.UsualWhole; u == nil || u.Minutes != 160 {
		t.Errorf("whole weeks: %+v", u)
	}
	if p := l.trend(1, l.rangeOf(Week, l.today), 5); len(p) != 5 || p[3].Minutes != 160 || !p[4].Current {
		t.Errorf("weeks: %+v", p)
	}
	if p := l.trend(1, l.rangeOf(Year, l.today), 5); len(p) != 12 || p[0].From != d("2026-01-01") || p[11].Minutes != 610 {
		t.Errorf("months of the year: %+v", p)
	}
	// A past week is compared as a whole.
	if s := l.activity(Activity{ID: 1}, l.rangeOf(Week, d("2026-12-21"))); s.Usual.Minutes != 160 || s.Usual.Periods != 3 {
		t.Errorf("past week: %+v", s.Usual)
	}
}

func TestUsualPaceIgnoresTimeBeforeTheJournal(t *testing.T) {
	h := newHarness(t)
	h.session("2026-12-29", 1, "", 30)
	l := h.ledger()
	if s := l.activity(Activity{ID: 1}, l.rangeOf(Week, l.today)); s.Usual != nil {
		t.Errorf("first week: %+v, want nothing to compare with", s.Usual)
	}
	h.session("2026-12-15", 1, "", 50) // a Tuesday: that week counts, the one before does not
	l = h.ledger()
	if s := l.activity(Activity{ID: 1}, l.rangeOf(Week, l.today)); s.Usual == nil || s.Usual.Periods != 2 || s.Usual.Minutes != 25 {
		t.Errorf("young journal: %+v", s.Usual)
	}
}

func TestUsualPaceStartsWithTheActivity(t *testing.T) {
	h := newHarness(t)
	h.session("2026-01-05", 1, "", 30) // an old journal
	h.session("2026-12-21", 2, "", 40) // music began last week
	l := h.ledger()
	if u := l.activity(Activity{ID: 2}, l.rangeOf(Week, l.today)).Usual; u == nil || u.Periods != 1 || u.Minutes != 40 {
		t.Errorf("week: %+v", u)
	}
	if u := l.activity(Activity{ID: 2}, l.rangeOf(Month, l.today)).Usual; u != nil {
		t.Errorf("month: %+v, want nothing to compare with", u)
	}
	if u := l.activity(Activity{ID: 3}, l.rangeOf(Week, l.today)).Usual; u != nil {
		t.Errorf("never done: %+v", u)
	}
}

func TestSessionWithoutDuration(t *testing.T) {
	h := newHarness(t)
	h.session("2026-12-30", 2, "Guitar", 0)
	h.session("2026-12-30", 2, "Guitar", 45)
	l := h.ledger()
	if s := l.activity(Activity{ID: 2}, l.rangeOf(Month, l.today)); s.Sessions != 2 || s.Minutes != 45 || s.Untimed != 1 {
		t.Errorf("%+v", s)
	}
}

func TestCalorieAverageUsesCountedDays(t *testing.T) {
	h := newHarness(t)
	h.meal("2026-12-29", "lunch", 800)
	h.meal("2026-12-29", "dinner", 1000)
	h.meal("2026-12-30", "lunch", 700) // one meal only
	h.meal("2026-12-30", "dinner", 0)  // not estimated
	h.meal("2026-12-31", "breakfast", 400)
	h.meal("2026-12-31", "lunch", 600) // today is not over
	l := h.ledger()
	m := l.mealStats(l.rangeOf(Week, l.today))
	if m.CountedDays != 1 || *m.Average != 1800 || m.Last7Counted != 1 || *m.Last7 != 1800 || m.UsualAverage != nil {
		t.Errorf("%+v", m)
	}
	days := l.calorieDays(d("2026-12-28"), d("2027-01-03"))
	if len(days) != 4 || days[3].Calories != 1000 || days[3].Counted || *days[3].Rolling != 1800 || days[0].Rolling != nil {
		t.Errorf("%+v", days)
	}
}

func TestDeletedEntriesLeaveTheStatistics(t *testing.T) {
	h := newHarness(t)
	e := h.session("2026-12-30", 1, "Running", 40)
	h.tx(func(tx *sql.Tx) error { _, err := deleteEntry(tx, e.ID); return err })
	if l := h.ledger(); l.sum(1, d("2026-01-01"), l.today) != (tally{}) || l.first != l.today {
		t.Errorf("%+v", l)
	}
}

func TestTenYearsStayFast(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	h := newHarness(t)
	h.tx(func(tx *sql.Tx) error {
		for i := range 3650 {
			for _, q := range []string{
				`INSERT INTO entries (kind, day, activity_id, minutes, source, created_at, updated_at) VALUES ('session', '%s', 1, 30, 'web', 0, 0)`,
				`INSERT INTO entries (kind, day, slot, menu, calories, source, created_at, updated_at) VALUES ('meal', '%s', 'lunch', 'x', 700, 'web', 0, 0)`,
			} {
				if _, err := tx.Exec(fmt.Sprintf(q, today()-Day(i))); err != nil {
					return err
				}
			}
		}
		return nil
	})
	r := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			h.do(h.request("GET", "/api/stats?period=year", nil))
		}
	})
	if ms := r.NsPerOp() / 1e6; ms > 2000 {
		t.Errorf("yearly statistics take %d ms", ms)
	} else {
		t.Logf("yearly statistics over ten years: %d ms", ms)
	}
}
