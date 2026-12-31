package main

import (
	"database/sql/driver"
	"fmt"
	"time"
)

// Day is a journal day, as a number of days since 1970-01-01. It is a calendar date with no time
// zone: "today" is worked out once, by today(), and everything else is plain arithmetic.
type Day int

// A Day ends at 4 a.m.: a snack at 1 a.m. belongs to the evening before.
const dayEndsAtHour = 4

const dayLayout = "2006-01-02"

// now is replaced in tests.
var now = time.Now

func nowMs() int64 { return now().UnixMilli() }

func today() Day {
	t := now()
	d := newDay(t.Year(), t.Month(), t.Day())
	if t.Hour() < dayEndsAtHour {
		d--
	}
	return d
}

func newDay(y int, m time.Month, d int) Day {
	return Day(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

func parseDay(s string) (Day, error) {
	t, err := time.Parse(dayLayout, s)
	if err != nil || t.Year() < 1970 {
		return 0, invalid("err.day", s)
	}
	return newDay(t.Date()), nil
}

func (d Day) date() time.Time { return time.Unix(int64(d)*86400, 0).UTC() }

func (d Day) String() string { return d.date().Format(dayLayout) }

func (d Day) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Day) UnmarshalText(b []byte) (err error) {
	*d, err = parseDay(string(b))
	return err
}

func (d Day) Value() (driver.Value, error) { return d.String(), nil }

func (d *Day) Scan(v any) (err error) {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("day: unexpected %T", v)
	}
	*d, err = parseDay(s)
	return err
}

// ---------------------------------------------------------------------------
// Periods

type Period string

const (
	Week  Period = "week"
	Month Period = "month"
	Year  Period = "year"
)

func parsePeriod(s string) (Period, error) {
	switch p := Period(s); p {
	case Week, Month, Year:
		return p, nil
	case "":
		return Week, nil
	}
	return "", invalid("err.period", s)
}

// start returns the first day of the period containing d. Weeks start on Monday.
func (p Period) start(d Day) Day {
	t := d.date()
	switch p {
	case Month:
		return newDay(t.Year(), t.Month(), 1)
	case Year:
		return newDay(t.Year(), 1, 1)
	}
	return d - Day((int(t.Weekday())+6)%7)
}

// shift returns the start of the period n periods away from the one starting at from.
func (p Period) shift(from Day, n int) Day {
	t := from.date()
	switch p {
	case Month:
		return newDay(t.Year(), t.Month()+time.Month(n), 1)
	case Year:
		return newDay(t.Year()+n, 1, 1)
	}
	return from + Day(7*n)
}

func (p Period) end(from Day) Day { return p.shift(from, 1) - 1 }

// sameStage returns, in the period starting at other, the day matching through in the period
// starting at from: the same weekday, day of the month or date, or the last day when a shorter
// month has no such day. The last day of a period always matches the last day of another.
func (p Period) sameStage(from, through, other Day) Day {
	last := p.end(other)
	if through == p.end(from) {
		return last
	}
	if p == Year {
		t := through.date()
		month := newDay(other.date().Year(), t.Month(), 1)
		return min(month+Day(t.Day()-1), Month.end(month))
	}
	return min(other+(through-from), last)
}
