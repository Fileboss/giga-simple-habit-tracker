package main

import (
	"database/sql"
	"fmt"
	"time"
)

// The rules about nights. A Night belongs to the Day of waking up: it is what the owner tells in
// the morning, and a bedtime at 5 a.m. raises no question. It is declared, never measured, so its
// bedtime, wake time and quality may each be missing.

const (
	kindNight = "night"
	maxSleep  = 18 * 60 // beyond, bedtime and wake time were surely swapped or mistyped
)

var qualities = []string{"good", "average", "bad"}

type Night struct {
	Bedtime  string `json:"bedtime,omitempty"`
	WakeTime string `json:"wake_time,omitempty"`
	Quality  string `json:"quality,omitempty"`
	Minutes  *int   `json:"minutes,omitempty"` // only with both times
}

// clock reads HH:MM as minutes since midnight.
func clock(s string) (int, bool) {
	if !timeFormat.MatchString(s) {
		return 0, false
	}
	return int(s[0]-'0')*600 + int(s[1]-'0')*60 + int(s[3]-'0')*10 + int(s[4]-'0'), true
}

func clockString(minutes int) string {
	minutes = (minutes%1440 + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

// sleepMinutes returns the time between going to bed and waking up on that day. It goes through
// real dates: the night the clocks change is an hour shorter or longer.
func sleepMinutes(day Day, bedtime, wakeTime string) *int {
	bed, ok1 := clock(bedtime)
	wake, ok2 := clock(wakeTime)
	if !ok1 || !ok2 {
		return nil
	}
	at := func(d Day, minutes int) time.Time {
		t := d.date()
		return time.Date(t.Year(), t.Month(), t.Day(), minutes/60, minutes%60, 0, 0, time.Local)
	}
	from := day
	if bed >= wake {
		from-- // in bed before midnight
	}
	n := int(at(day, wake).Sub(at(from, bed)).Minutes())
	return &n
}

// sinceMidnight places a bedtime around the midnight that starts the day: 23:30 is -30, 00:30 is
// 30. Their average is midnight, where that of the plain hours would be noon.
func (n Night) sinceMidnight() (int, bool) {
	bed, ok := clock(n.Bedtime)
	if !ok {
		return 0, false
	}
	limit := 12 * 60 // without a wake time, an afternoon or evening hour is from the day before
	if wake, ok := clock(n.WakeTime); ok {
		limit = wake
	}
	if bed >= limit {
		bed -= 24 * 60
	}
	return bed, true
}

func loadNights(q querier) (map[Day]Night, error) {
	nights := map[Day]Night{}
	return nights, each(q, func(r *sql.Rows) error {
		var d Day
		var n Night
		if err := r.Scan(&d, &n.Bedtime, &n.WakeTime, &n.Quality); err != nil {
			return err
		}
		n.Minutes = sleepMinutes(d, n.Bedtime, n.WakeTime)
		nights[d] = n
		return nil
	}, `SELECT day, bedtime, wake_time, quality FROM entries WHERE kind = 'night' AND deleted_at IS NULL`)
}

type SleepStats struct {
	Nights   int    `json:"nights"`
	Average  *int   `json:"average_minutes"`
	Bedtime  string `json:"average_bedtime,omitempty"`
	WakeTime string `json:"average_wake_time,omitempty"`
	Good     int    `json:"good_nights"`
	Fair     int    `json:"average_nights"`
	Bad      int    `json:"bad_nights"`
	Usual    *int   `json:"usual_average_minutes,omitempty"`
}

// sleep sums up the nights of a stretch. Each average is over the nights where the fact is known.
func (l *ledger) sleep(from, to Day) (s SleepStats) {
	var minutes, bed, wake mean
	for d := max(from, l.first); d <= min(to, l.today); d++ {
		n, ok := l.nights[d]
		if !ok {
			continue
		}
		s.Nights++
		if n.Minutes != nil {
			minutes.add(*n.Minutes)
		}
		if v, ok := n.sinceMidnight(); ok {
			bed.add(v)
		}
		if v, ok := clock(n.WakeTime); ok {
			wake.add(v)
		}
		switch n.Quality {
		case "good":
			s.Good++
		case "average":
			s.Fair++
		case "bad":
			s.Bad++
		}
	}
	s.Average = minutes.value()
	if v := bed.value(); v != nil {
		s.Bedtime = clockString(*v)
	}
	if v := wake.value(); v != nil {
		s.WakeTime = clockString(*v)
	}
	return s
}

// sleepStats adds the usual average, over the whole previous periods.
func (l *ledger) sleepStats(r PeriodRange) SleepStats {
	s := l.sleep(r.From, r.To)
	if ss := usualStretches(firstDay(l.nights, l.today), r.Period, r.From, r.To); len(ss) > 0 {
		s.Usual = l.sleep(ss[len(ss)-1].from, ss[0].to).Average
	}
	return s
}

type NightDay struct {
	Day Day `json:"day"`
	*Night
}

// nightDays gives every day, those without a night included.
func (l *ledger) nightDays(from, to Day) []NightDay {
	out := []NightDay{}
	for d := from; d <= min(to, l.today); d++ {
		x := NightDay{Day: d}
		if n, ok := l.nights[d]; ok {
			x.Night = &n
		}
		out = append(out, x)
	}
	return out
}

type SleepMonth struct {
	From Day `json:"from"`
	SleepStats
}

func (l *ledger) sleepMonths(year PeriodRange) []SleepMonth {
	var out []SleepMonth
	for f := year.From; f <= year.To; f = Month.shift(f, 1) {
		out = append(out, SleepMonth{f, l.sleep(f, Month.end(f))})
	}
	return out
}
