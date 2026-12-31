package main

import (
	"cmp"
	"database/sql"
	"fmt"
	"math"
	"slices"
)

// The review: a year in figures. Like stats.go it works on plain data, here the entries of the year.

// Nothing is added up across activities: hours of sport and hours of video games make no total.
type Review struct {
	Days       int              `json:"days"` // days of the year so far
	LoggedDays int              `json:"logged_days"`
	Activities []ReviewActivity `json:"activities"`
	Sleep      ReviewSleep      `json:"sleep"`

	Meals           int          `json:"meals"`
	DifferentMenus  int          `json:"different_menus"`
	TopMenus        []MenuCount  `json:"most_frequent_menus"`
	AverageCalories *int         `json:"average_estimated_calories_per_day"`
	CountedDays     int          `json:"counted_days"`
	HeaviestDay     *DayCalories `json:"heaviest_day"`
	LightestDay     *DayCalories `json:"lightest_day"`
	WeekdayCalories [7]*int      `json:"average_calories_by_weekday"` // from Monday
	MonthCalories   [12]*int     `json:"average_calories_by_month"`
	Slots           []ReviewSlot `json:"slots"`
	FullMealDays    int          `json:"days_with_two_meals_or_more"`
	Tags            []ReviewTag  `json:"tags"`
}

type ReviewSleep struct {
	SleepStats
	MonthMinutes [12]*int `json:"average_minutes_by_month"`
	MonthGood    [12]int  `json:"good_nights_by_month"`
	MonthBad     [12]int  `json:"bad_nights_by_month"`
}

func (l *ledger) reviewSleep(from, through Day) ReviewSleep {
	r := ReviewSleep{SleepStats: l.sleep(from, through)}
	for f := Month.start(from); f <= through; f = Month.shift(f, 1) {
		s := l.sleep(f, min(Month.end(f), through))
		m := monthOf(f)
		r.MonthMinutes[m], r.MonthGood[m], r.MonthBad[m] = s.Average, s.Good, s.Bad
	}
	return r
}

type ReviewActivity struct {
	ID            int64          `json:"activity_id"`
	Name          string         `json:"name"`
	Color         int            `json:"color"`
	Counts        string         `json:"counts"` // see Activity
	Measure       string         `json:"measure"`
	Sessions      int            `json:"sessions"`
	Minutes       int            `json:"minutes"`
	Untimed       int            `json:"sessions_without_duration"`
	Days          int            `json:"days"`
	TitleCount    int            `json:"different_titles"`
	NewTitles     int            `json:"new_titles"` // never met before this year
	Titles        []ReviewTitle  `json:"titles"`     // most time first
	Average       int            `json:"average_minutes"`
	Longest       *ReviewSession `json:"longest_session"`
	Run           *Run           `json:"most_days_in_a_row"`
	MonthMinutes  [12]int        `json:"minutes_by_month"`
	MonthSessions [12]int        `json:"sessions_by_month"`
	MonthDays     [12]int        `json:"days_by_month"`
}

type ReviewTitle struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Sessions int    `json:"sessions"`
	Days     int    `json:"days"`
	Minutes  int    `json:"minutes"`
	last     Day
}

type ReviewSession struct {
	Day     Day    `json:"day"`
	Subject string `json:"subject,omitempty"`
	Minutes int    `json:"minutes"`
}

type ReviewSlot struct {
	Slot            string `json:"slot"`
	Meals           int    `json:"meals"`
	AverageCalories *int   `json:"average_estimated_calories"`
	UsualTime       string `json:"usual_time,omitempty"`
}

type ReviewTag struct {
	Name  string `json:"name"`
	Meals int    `json:"meals"`
	// WholeDays: over, with at least two meals, all of them carrying the tag. One meal alone would
	// say little about a day; SomeDays is the figure that makes sense for a tag such as restaurant.
	WholeDays       int  `json:"whole_days"`
	SomeDays        int  `json:"days_with_at_least_one"`
	AverageCalories *int `json:"average_estimated_calories_per_meal"`
	Run             *Run `json:"most_whole_days_in_a_row"`
	// Counted is the figure the owner chose for this tag, WholeDays or SomeDays; and by month.
	CountsWholeDays bool    `json:"counts_whole_days"`
	Counted         int     `json:"counted_days"`
	MonthDays       [12]int `json:"counted_days_by_month"`
}

type DayCalories struct {
	Day      Day `json:"day"`
	Calories int `json:"calories"`
}

type MenuCount struct {
	Menu  string `json:"menu"`
	Meals int    `json:"meals"`
}

type Run struct {
	Days int `json:"days"`
	From Day `json:"from"`
}

// longestRun returns the most days in a row, the earliest when equal, or nil without any day.
func longestRun(days map[Day]bool) *Run {
	var best *Run
	for d := range days {
		if days[d-1] {
			continue // counted from its first day
		}
		n := 1
		for days[d+Day(n)] {
			n++
		}
		if best == nil || n > best.Days || n == best.Days && d < best.From {
			best = &Run{n, d}
		}
	}
	return best
}

// mean adds up what is known and returns the rounded average, or nil.
type mean struct{ sum, n int }

func (m *mean) add(v int) { m.sum += v; m.n++ }

func (m mean) value() *int {
	if m.n == 0 {
		return nil
	}
	v := int(math.Round(float64(m.sum) / float64(m.n)))
	return &v
}

func weekdayOf(d Day) int { return int(d - Week.start(d)) }

func buildReview(es []Entry, as []Activity, ts []Tag, from, through, today Day) Review {
	r := Review{Days: int(through - from + 1), Activities: []ReviewActivity{}, TopMenus: []MenuCount{}, Slots: []ReviewSlot{}, Tags: []ReviewTag{}}
	logged := map[Day]bool{}
	for _, e := range es {
		logged[e.Day] = true
	}
	r.LoggedDays = len(logged)
	r.reviewSessions(es, as, from)
	r.reviewMeals(es, ts, today)
	return r
}

func monthOf(d Day) int { return int(d.date().Month()) - 1 }

func (r *Review) reviewSessions(es []Entry, as []Activity, from Day) {
	for _, a := range as {
		x := ReviewActivity{ID: a.ID, Name: a.Name, Color: a.Color, Counts: a.Counts, Measure: a.Measure, Titles: []ReviewTitle{}}
		days, titles, timed := map[Day]bool{}, map[string]*ReviewTitle{}, mean{}
		for _, s := range a.Subjects {
			titles[s.Name] = &ReviewTitle{ID: s.ID, Name: s.Name}
		}
		for _, e := range es {
			if e.ActivityID != a.ID {
				continue
			}
			x.Sessions++
			if !days[e.Day] {
				days[e.Day] = true
				x.MonthDays[monthOf(e.Day)]++
			}
			minutes := 0
			if e.Minutes == nil {
				x.Untimed++
			} else {
				minutes = *e.Minutes
				timed.add(minutes)
				if x.Longest == nil || minutes > x.Longest.Minutes {
					x.Longest = &ReviewSession{e.Day, e.Subject, minutes}
				}
			}
			x.MonthMinutes[monthOf(e.Day)] += minutes
			x.MonthSessions[monthOf(e.Day)]++
			if t := titles[e.Subject]; t != nil {
				t.Sessions++
				if t.last != e.Day { // entries come day after day
					t.last = e.Day
					t.Days++
				}
				t.Minutes += minutes
			}
		}
		if x.Sessions == 0 {
			continue
		}
		for _, s := range a.Subjects {
			if t := titles[s.Name]; t.Sessions > 0 {
				x.Titles = append(x.Titles, *t)
				if s.FirstDay != nil && *s.FirstDay >= from {
					x.NewTitles++
				}
			}
		}
		slices.SortStableFunc(x.Titles, func(a, b ReviewTitle) int {
			return cmp.Or(cmp.Compare(b.Minutes, a.Minutes), cmp.Compare(b.Sessions, a.Sessions))
		})
		x.TitleCount = len(x.Titles)
		x.Titles = x.Titles[:min(len(x.Titles), 50)]
		x.Minutes, x.Days, x.Run = timed.sum, len(days), longestRun(days)
		if v := timed.value(); v != nil {
			x.Average = *v
		}
		r.Activities = append(r.Activities, x)
	}
}

func (r *Review) reviewMeals(es []Entry, ts []Tag, today Day) {
	type mealsOfDay struct {
		mealDay
		tags map[string]int
	}
	days, menus := map[Day]*mealsOfDay{}, map[string]*MenuCount{}
	slotCalories, slotTimes, slotMeals := map[string]*mean{}, map[string]*mean{}, map[string]int{}
	for _, s := range slots {
		slotCalories[s], slotTimes[s] = &mean{}, &mean{}
	}
	tagCalories, tagMeals := map[string]*mean{}, map[string]int{}
	for _, t := range ts {
		tagCalories[t.Name] = &mean{}
	}
	for _, e := range es {
		if e.Kind != kindMeal {
			continue
		}
		r.Meals++
		d := days[e.Day]
		if d == nil {
			d = &mealsOfDay{tags: map[string]int{}}
			days[e.Day] = d
		}
		d.Meals++
		slotMeals[e.Slot]++
		if e.Calories != nil {
			d.Estimated++
			d.Calories += *e.Calories
			slotCalories[e.Slot].add(*e.Calories)
		}
		var h, m int
		if n, _ := fmt.Sscanf(e.Time, "%d:%d", &h, &m); n == 2 {
			if h < dayEndsAtHour {
				h += 24
			}
			slotTimes[e.Slot].add(h*60 + m)
		}
		for _, t := range e.Tags {
			d.tags[t]++
			tagMeals[t]++
			if e.Calories != nil {
				tagCalories[t].add(*e.Calories)
			}
		}
		key := matchKey(e.Menu)
		if menus[key] == nil {
			menus[key] = &MenuCount{Menu: e.Menu}
		}
		menus[key].Meals++
	}

	whole, some := map[string]map[Day]bool{}, map[string]map[Day]bool{}
	for _, t := range ts {
		whole[t.Name], some[t.Name] = map[Day]bool{}, map[Day]bool{}
	}
	var calories mean
	var weekdays [7]mean
	var months [12]mean
	for day, d := range days {
		if d.Meals >= 2 && day < today {
			r.FullMealDays++
		}
		for t, n := range d.tags {
			some[t][day] = true
			if n == d.Meals && d.Meals >= 2 && day < today {
				whole[t][day] = true
			}
		}
		if day >= today || d.Estimated < 2 {
			continue // not a counted day
		}
		calories.add(d.Calories)
		weekdays[weekdayOf(day)].add(d.Calories)
		months[monthOf(day)].add(d.Calories)
		if h := r.HeaviestDay; h == nil || d.Calories > h.Calories || d.Calories == h.Calories && day < h.Day {
			r.HeaviestDay = &DayCalories{day, d.Calories}
		}
		if l := r.LightestDay; l == nil || d.Calories < l.Calories || d.Calories == l.Calories && day < l.Day {
			r.LightestDay = &DayCalories{day, d.Calories}
		}
	}
	r.AverageCalories, r.CountedDays = calories.value(), calories.n
	for i, w := range weekdays {
		r.WeekdayCalories[i] = w.value()
	}
	for i, m := range months {
		r.MonthCalories[i] = m.value()
	}
	for _, s := range slots {
		if slotMeals[s] == 0 {
			continue
		}
		x := ReviewSlot{Slot: s, Meals: slotMeals[s], AverageCalories: slotCalories[s].value()}
		if t := slotTimes[s]; t.n >= 5 && s != "snack" { // snacks have no usual time
			v := *t.value()
			x.UsualTime = fmt.Sprintf("%02d:%02d", v/60%24, v%60)
		}
		r.Slots = append(r.Slots, x)
	}
	for _, t := range ts {
		x := ReviewTag{Name: t.Name, Meals: tagMeals[t.Name], WholeDays: len(whole[t.Name]), SomeDays: len(some[t.Name]),
			AverageCalories: tagCalories[t.Name].value(), Run: longestRun(whole[t.Name]), CountsWholeDays: t.WholeDays}
		counted := some[t.Name]
		if t.WholeDays {
			counted = whole[t.Name]
		}
		x.Counted = len(counted)
		for d := range counted {
			x.MonthDays[monthOf(d)]++
		}
		r.Tags = append(r.Tags, x)
	}
	r.DifferentMenus = len(menus)
	for _, m := range menus {
		if m.Meals > 1 {
			r.TopMenus = append(r.TopMenus, *m)
		}
	}
	slices.SortFunc(r.TopMenus, func(a, b MenuCount) int { return cmp.Or(cmp.Compare(b.Meals, a.Meals), cmp.Compare(a.Menu, b.Menu)) })
	r.TopMenus = r.TopMenus[:min(len(r.TopMenus), 8)]
}

type YearReview struct {
	PeriodRange
	Review Review `json:"review"`
	// Previous is the year before up to the same date, when the journal covers it.
	Previous *Review `json:"previous_year_at_the_same_date"`
}

func yearReview(tx *sql.Tx, at Day) (YearReview, error) {
	l, err := loadLedger(tx)
	if err != nil {
		return YearReview{}, err
	}
	as, err := activities(tx)
	if err != nil {
		return YearReview{}, err
	}
	ts, err := tags(tx)
	if err != nil {
		return YearReview{}, err
	}
	out := YearReview{PeriodRange: l.rangeOf(Year, at)}
	es, err := entries(tx, entryFilter{From: out.From, To: out.Through})
	if err != nil {
		return YearReview{}, err
	}
	out.Review = buildReview(es, as, ts, out.From, out.Through, l.today)
	out.Review.Sleep = l.reviewSleep(out.From, out.Through)
	for _, s := range usualStretches(l.first, Year, out.From, out.Through) {
		if es, err = entries(tx, entryFilter{From: s.from, To: s.to}); err != nil {
			return YearReview{}, err
		}
		previous := buildReview(es, as, ts, s.from, s.to, l.today)
		previous.Sleep = l.reviewSleep(s.from, s.to)
		out.Previous = &previous
	}
	return out, nil
}
