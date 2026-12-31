package main

import (
	"database/sql"
	"math"
)

// The ledger is the journal reduced to one line per day: enough for every statistic, and small
// enough (a few thousand lines after ten years) to be read whole for each request. All the rules
// about statistics are here, on plain data, away from SQL and HTTP.

type tally struct {
	Sessions int
	Days     int
	Minutes  int
	Untimed  int // sessions without a duration: counted in the frequency, not in the time
}

func (t *tally) add(o tally) {
	t.Days += o.Days
	t.Sessions += o.Sessions
	t.Minutes += o.Minutes
	t.Untimed += o.Untimed
}

type mealDay struct {
	Meals     int
	Estimated int // meals with estimated calories
	Calories  int
}

type ledger struct {
	today    Day
	first    Day // day of the first entry; today when the journal is empty
	sessions map[int64]map[Day]tally
	meals    map[Day]mealDay
	nights   map[Day]Night
}

func loadLedger(q querier) (*ledger, error) {
	l := &ledger{today: today(), sessions: map[int64]map[Day]tally{}, meals: map[Day]mealDay{}}
	l.first = l.today
	err := each(q, func(r *sql.Rows) error {
		var id int64
		var d Day
		var t tally
		if err := r.Scan(&d, &id, &t.Sessions, &t.Minutes, &t.Untimed); err != nil {
			return err
		}
		if l.sessions[id] == nil {
			l.sessions[id] = map[Day]tally{}
		}
		t.Days = 1
		l.sessions[id][d] = t
		l.first = min(l.first, d)
		return nil
	}, `SELECT day, activity_id, COUNT(*), COALESCE(SUM(minutes), 0), SUM(minutes IS NULL)
		FROM entries WHERE kind = 'session' AND deleted_at IS NULL GROUP BY day, activity_id`)
	if err != nil {
		return nil, err
	}
	err = each(q, func(r *sql.Rows) error {
		var d Day
		var m mealDay
		if err := r.Scan(&d, &m.Meals, &m.Estimated, &m.Calories); err != nil {
			return err
		}
		l.meals[d] = m
		l.first = min(l.first, d)
		return nil
	}, `SELECT day, COUNT(*), COUNT(calories), COALESCE(SUM(calories), 0)
		FROM entries WHERE kind = 'meal' AND deleted_at IS NULL GROUP BY day`)
	if err != nil {
		return nil, err
	}
	l.nights, err = loadNights(q)
	l.first = firstDay(l.nights, l.first)
	return l, err
}

// subjectLedger is the ledger of a single subject, filed under activity 0.
func subjectLedger(q querier, subject int64) (*ledger, error) {
	l := &ledger{today: today(), sessions: map[int64]map[Day]tally{0: {}}}
	l.first = l.today
	return l, each(q, func(r *sql.Rows) error {
		var d Day
		var t tally
		if err := r.Scan(&d, &t.Sessions, &t.Minutes); err != nil {
			return err
		}
		t.Days = 1
		l.sessions[0][d] = t
		l.first = min(l.first, d)
		return nil
	}, `SELECT day, COUNT(*), COALESCE(SUM(minutes), 0) FROM entries WHERE subject_id = ? AND deleted_at IS NULL GROUP BY day`, subject)
}

func (l *ledger) sum(activity int64, from, to Day) tally {
	var t tally
	days := l.sessions[activity]
	for d := max(from, l.first); d <= min(to, l.today); d++ {
		t.add(days[d])
	}
	return t
}

// counted says whether a day enters the calorie average: it is over and has at least two meals
// with estimated calories. Without this rule, a day with only lunch logged would pass for a fast.
func (l *ledger) counted(d Day) bool { return d < l.today && l.meals[d].Estimated >= 2 }

// calories returns the average per counted day, or nil without any counted day.
func (l *ledger) calories(from, to Day) (average *int, counted int) {
	total := 0
	for d := max(from, l.first); d <= to && d < l.today; d++ {
		if l.counted(d) {
			total += l.meals[d].Calories
			counted++
		}
	}
	if counted == 0 {
		return nil, 0
	}
	a := int(math.Round(float64(total) / float64(counted)))
	return &a, counted
}

// ---------------------------------------------------------------------------
// Usual pace

func firstDay[V any](days map[Day]V, none Day) Day {
	first := none
	for d := range days {
		first = min(first, d)
	}
	return first
}

// stretch is an inclusive range of days.
type stretch struct{ from, to Day }

// How many previous periods make the usual pace.
var usualPeriods = map[Period]int{Week: 4, Month: 3, Year: 1}

// usualStretches returns the earlier stretches the period [from, through] is compared with: the
// same days of the previous periods, so that a Monday is not compared with whole weeks. A period
// counts only if what is compared had begun by its first quarter: before the first session of an
// activity there is no pace, not a pace of zero.
func usualStretches(first Day, p Period, from, through Day) []stretch {
	var out []stretch
	for i := 1; i <= usualPeriods[p]; i++ {
		f := p.shift(from, -i)
		if first > f+(p.end(f)-f+1)/4 {
			break
		}
		out = append(out, stretch{f, p.sameStage(from, through, f)})
	}
	return out
}

type Usual struct {
	Sessions float64 `json:"sessions"`
	Days     float64 `json:"days"`
	Minutes  int     `json:"minutes"`
	Periods  int     `json:"periods"` // how many previous periods it is averaged over
}

func (l *ledger) usual(activity int64, p Period, from, through Day) *Usual {
	ss := usualStretches(firstDay(l.sessions[activity], l.today), p, from, through)
	if len(ss) == 0 {
		return nil
	}
	var t tally
	for _, s := range ss {
		t.add(l.sum(activity, s.from, s.to))
	}
	n := float64(len(ss))
	return &Usual{Sessions: math.Round(float64(t.Sessions)/n*10) / 10, Days: math.Round(float64(t.Days)/n*10) / 10, Minutes: int(math.Round(float64(t.Minutes) / n)), Periods: len(ss)}
}

// ---------------------------------------------------------------------------
// What the app and the agent get

type PeriodRange struct {
	Period  Period `json:"period"`
	From    Day    `json:"from"`
	To      Day    `json:"to"`
	Through Day    `json:"through"` // last day that has happened: today in the current period
	Current bool   `json:"current"`
}

func (l *ledger) rangeOf(p Period, at Day) PeriodRange {
	at = min(at, l.today)
	from := p.start(at)
	to := p.end(from)
	return PeriodRange{Period: p, From: from, To: to, Through: min(to, l.today), Current: l.today <= to}
}

type TrendPoint struct {
	From     Day  `json:"from"`
	Sessions int  `json:"sessions"`
	Days     int  `json:"days"`
	Minutes  int  `json:"minutes"`
	Current  bool `json:"current,omitempty"`
}

type ActivityStats struct {
	ActivityID int64  `json:"activity_id"`
	Name       string `json:"name"`
	Color      int    `json:"color"`
	Measure    string `json:"measure"`
	Sessions   int    `json:"sessions"`
	Days       int    `json:"days"`
	Minutes    int    `json:"minutes"`
	Untimed    int    `json:"sessions_without_duration"`
	// Usual is for the same days of the previous periods, UsualWhole for the whole periods.
	Usual      *Usual       `json:"usual_pace_at_this_stage"`
	UsualWhole *Usual       `json:"usual_pace_whole_period"`
	LastDay    *Day         `json:"last_session_day"`
	DaysSince  *int         `json:"days_since_last_session"`
	Trend      []TrendPoint `json:"trend,omitempty"`
}

// trend gives the last n weeks or months up to the period, or the twelve months of a year.
func (l *ledger) trend(activity int64, r PeriodRange, n int) []TrendPoint {
	p, from := r.Period, r.From
	if p == Year {
		p, from, n = Month, Month.shift(r.From, 11), 12
	}
	var out []TrendPoint
	for i := n - 1; i >= 0; i-- {
		f := p.shift(from, -i)
		e := p.end(f)
		t := l.sum(activity, f, e)
		out = append(out, TrendPoint{From: f, Sessions: t.Sessions, Days: t.Days, Minutes: t.Minutes, Current: l.today >= f && l.today <= e})
	}
	return out
}

func (l *ledger) activity(a Activity, r PeriodRange) ActivityStats {
	t := l.sum(a.ID, r.From, r.To)
	s := ActivityStats{ActivityID: a.ID, Name: a.Name, Color: a.Color, Measure: a.Measure, Sessions: t.Sessions, Days: t.Days, Minutes: t.Minutes, Untimed: t.Untimed,
		Usual: l.usual(a.ID, r.Period, r.From, r.Through), UsualWhole: l.usual(a.ID, r.Period, r.From, r.To)}
	for d := range l.sessions[a.ID] {
		if d <= l.today && (s.LastDay == nil || d > *s.LastDay) {
			s.LastDay = &d
		}
	}
	if s.LastDay != nil {
		n := int(l.today - *s.LastDay)
		s.DaysSince = &n
	}
	return s
}

type MealStats struct {
	Average     *int `json:"average_estimated_calories"`
	CountedDays int  `json:"counted_days"`
	Days        int  `json:"days"`
	Meals       int  `json:"meals"`
	// Last7: the seven days before today, whatever the period.
	Last7        *int `json:"average_last_7_days"`
	Last7Counted int  `json:"counted_last_7_days"`
	UsualAverage *int `json:"usual_average"`
}

func (l *ledger) mealStats(r PeriodRange) MealStats {
	m := MealStats{Days: int(r.Through - r.From + 1)}
	for d := max(r.From, l.first); d <= r.Through; d++ {
		m.Meals += l.meals[d].Meals
	}
	m.Average, m.CountedDays = l.calories(r.From, r.To)
	m.Last7, m.Last7Counted = l.calories(l.today-7, l.today-1)
	if ss := usualStretches(firstDay(l.meals, l.today), r.Period, r.From, r.To); len(ss) > 0 {
		// Previous periods touch each other: one average over all their counted days.
		m.UsualAverage, _ = l.calories(ss[len(ss)-1].from, ss[0].to)
	}
	return m
}

type CaloriePoint struct {
	Day      Day  `json:"day"`
	Calories int  `json:"calories"`
	Meals    int  `json:"meals"`
	Counted  bool `json:"counted"`
	Rolling  *int `json:"rolling,omitempty"` // average of the seven days ending here
}

func (l *ledger) calorieDays(from, to Day) []CaloriePoint {
	out := []CaloriePoint{}
	for d := from; d <= min(to, l.today); d++ {
		m := l.meals[d]
		p := CaloriePoint{Day: d, Calories: m.Calories, Meals: m.Meals, Counted: l.counted(d)}
		p.Rolling, _ = l.calories(d-6, d)
		out = append(out, p)
	}
	return out
}

type CalorieMonth struct {
	From        Day  `json:"from"`
	Average     *int `json:"average"`
	CountedDays int  `json:"counted_days"`
}

func (l *ledger) calorieMonths(r PeriodRange) []CalorieMonth {
	var out []CalorieMonth
	for f := r.From; f <= r.To; f = Month.shift(f, 1) {
		m := CalorieMonth{From: f}
		m.Average, m.CountedDays = l.calories(f, Month.end(f))
		out = append(out, m)
	}
	return out
}
