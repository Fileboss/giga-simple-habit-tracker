package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The journal: activities, subjects and entries. The web app and the MCP tools both write through
// these functions, so that a rule is written once.

var errNotFound = errors.New("not found")

// invalidError is a refusal the owner or the agent can act on. It is shown as is.
type invalidError struct {
	key  string
	args []any
}

func (e invalidError) Error() string { return tf(e.key, e.args...) }

func invalid(key string, args ...any) error { return invalidError{key, args} }

const (
	maxName      = 80
	maxText      = 1000
	maxBreakdown = 2000
	maxMinutes   = 24 * 60
	maxCalories  = 20000
	colorCount   = 8 // colors of app.css (--a0 to --a7)
	trashDays    = 30
)

// matchKey makes "Vélo", "velo" and " VÉLO " the same name.
func matchKey(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
	return strings.Join(strings.Fields(s), " ")
}

// cleanName is for one-line names: no control character, single spaces.
func cleanName(s string) (string, error) {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if utf8.RuneCountInString(s) > maxName {
		return "", invalid("err.tooLong", maxName)
	}
	return norm.NFC.String(s), nil
}

func cleanText(s string, limit int) (string, error) {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) > limit {
		return "", invalid("err.tooLong", limit)
	}
	return s, nil
}

// ---------------------------------------------------------------------------
// Activities

type Activity struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Color    int       `json:"color"`
	Archived bool      `json:"archived"`
	Counts   string    `json:"counts"`  // "books": the subjects are titles, and their number means something
	Measure  string    `json:"measure"` // time, times or days: what sums it up
	Entries  int       `json:"entries"` // trashed ones included: an activity still used cannot be deleted
	Subjects []Subject `json:"subjects"`
}

// Subject comes with its totals since the start: "6 h 30 on The Lord of the Rings".
type Subject struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Sessions int    `json:"sessions"`
	Days     int    `json:"days"`
	Minutes  int    `json:"minutes"`
	Untimed  int    `json:"sessions_without_duration"`
	FirstDay *Day   `json:"first_day"` // nil when nothing uses it any more
	LastDay  *Day   `json:"last_day"`
}

// matches says whether each word searched is somewhere in the name: "age empire" finds "Age of
// Empires II". Case and accents do not count.
func (s Subject) matches(search string) bool {
	key := matchKey(s.Name)
	for _, word := range strings.Fields(matchKey(search)) {
		if !strings.Contains(key, word) {
			return false
		}
	}
	return true
}

// activities returns every activity in creation order, subjects from most to least used.
func activities(q querier) ([]Activity, error) {
	out, err := collect(q, func(r *sql.Rows) (Activity, error) {
		a := Activity{Subjects: []Subject{}}
		err := r.Scan(&a.ID, &a.Name, &a.Color, &a.Archived, &a.Counts, &a.Measure, &a.Entries)
		return a, err
	}, `SELECT id, name, color, archived, counts, measure, (SELECT COUNT(*) FROM entries e WHERE e.activity_id = a.id) FROM activities a ORDER BY id`)
	if err != nil {
		return nil, err
	}
	err = each(q, func(r *sql.Rows) error {
		var activity int64
		var s Subject
		if err := r.Scan(&activity, &s.ID, &s.Name, &s.Sessions, &s.Days, &s.Minutes, &s.Untimed, &s.FirstDay, &s.LastDay); err != nil {
			return err
		}
		i := slices.IndexFunc(out, func(a Activity) bool { return a.ID == activity })
		out[i].Subjects = append(out[i].Subjects, s)
		return nil
	}, `SELECT s.activity_id, s.id, s.name, COUNT(e.id) AS n, COUNT(DISTINCT e.day), COALESCE(SUM(e.minutes), 0), COUNT(e.id) - COUNT(e.minutes), MIN(e.day), MAX(e.day) FROM subjects s
		LEFT JOIN entries e ON e.subject_id = s.id AND e.deleted_at IS NULL GROUP BY s.id ORDER BY n DESC, s.id`)
	return out, err
}

var measures = []string{"time", "times", "days"}

func findActivity(q querier, id int64) (Activity, error) {
	all, err := activities(q)
	if err != nil {
		return Activity{}, err
	}
	for _, a := range all {
		if a.ID == id {
			return a, nil
		}
	}
	return Activity{}, errNotFound
}

// activityByName is for the agent. The error lists what exists, so that it can correct itself.
func activityByName(q querier, name string) (Activity, error) {
	all, err := activities(q)
	if err != nil {
		return Activity{}, err
	}
	var names []string
	for _, a := range all {
		if matchKey(a.Name) == matchKey(name) {
			return a, nil
		}
		if !a.Archived {
			names = append(names, a.Name)
		}
	}
	return Activity{}, invalid("err.unknownActivity", name, strings.Join(names, ", "))
}

func createActivity(tx *sql.Tx, name string) (Activity, error) {
	name, err := cleanName(name)
	if err != nil {
		return Activity{}, err
	}
	if name == "" {
		return Activity{}, invalid("err.nameRequired")
	}
	all, err := activities(tx)
	if err != nil {
		return Activity{}, err
	}
	used := make([]int, colorCount)
	for _, a := range all {
		if matchKey(a.Name) == matchKey(name) {
			return Activity{}, invalid("err.activityExists", a.Name)
		}
		if a.Archived {
			used[a.Color%colorCount]++
		} else {
			used[a.Color%colorCount] += 1000 // the color of an archived activity is almost free
		}
	}
	color := slices.Index(used, slices.Min(used)) // the least used, in palette order
	res, err := tx.Exec(`INSERT INTO activities (name, match_key, color) VALUES (?, ?, ?)`, name, matchKey(name), color)
	if err != nil {
		return Activity{}, err
	}
	id, err := res.LastInsertId()
	return Activity{ID: id, Name: name, Color: color, Measure: "time", Subjects: []Subject{}}, err
}

type activityPatch struct {
	Name     *string `json:"name"`
	Color    *int    `json:"color"`
	Archived *bool   `json:"archived"`
	Counts   *string `json:"counts"`
	Measure  *string `json:"measure"`
}

func updateActivity(tx *sql.Tx, id int64, p activityPatch) error {
	a, err := findActivity(tx, id)
	if err != nil {
		return err
	}
	if p.Name != nil {
		if a.Name, err = cleanName(*p.Name); err != nil {
			return err
		}
		if a.Name == "" {
			return invalid("err.nameRequired")
		}
		var other string
		err := tx.QueryRow(`SELECT name FROM activities WHERE match_key = ? AND id <> ?`, matchKey(a.Name), id).Scan(&other)
		if err == nil {
			return invalid("err.activityExists", other)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if p.Color != nil {
		if *p.Color < 0 || *p.Color >= colorCount {
			return invalid("err.badRequest")
		}
		a.Color = *p.Color
	}
	if p.Archived != nil {
		a.Archived = *p.Archived
	}
	if p.Counts != nil {
		if a.Counts, err = cleanName(*p.Counts); err != nil {
			return err
		}
	}
	if p.Measure != nil {
		if !slices.Contains(measures, *p.Measure) {
			return invalid("err.badRequest")
		}
		a.Measure = *p.Measure
	}
	_, err = tx.Exec(`UPDATE activities SET name = ?, match_key = ?, color = ?, archived = ?, counts = ?, measure = ? WHERE id = ?`,
		a.Name, matchKey(a.Name), a.Color, a.Archived, a.Counts, a.Measure, id)
	return err
}

func deleteActivity(tx *sql.Tx, id int64) error {
	a, err := findActivity(tx, id)
	if err != nil {
		return err
	}
	if a.Entries > 0 {
		return invalid("err.activityUsed")
	}
	_, err = tx.Exec(`DELETE FROM activities WHERE id = ?`, id)
	return err
}

// ---------------------------------------------------------------------------
// Subjects

// subjectID finds the subject of that name, or creates it. An empty name means no subject.
func subjectID(tx *sql.Tx, activity int64, name string) (id *int64, created bool, err error) {
	if name, err = cleanName(name); err != nil || name == "" {
		return nil, false, err
	}
	var n int64
	err = tx.QueryRow(`SELECT id FROM subjects WHERE activity_id = ? AND match_key = ?`, activity, matchKey(name)).Scan(&n)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return &n, false, err
	}
	res, err := tx.Exec(`INSERT INTO subjects (activity_id, name, match_key) VALUES (?, ?, ?)`, activity, name, matchKey(name))
	if err != nil {
		return nil, false, err
	}
	n, err = res.LastInsertId()
	return &n, true, err
}

// keepSubject adds a subject that stays even before anything uses it.
func keepSubject(tx *sql.Tx, activity int64, name string) (Subject, error) {
	if _, err := findActivity(tx, activity); err != nil {
		return Subject{}, err
	}
	id, _, err := subjectID(tx, activity, name)
	if err != nil {
		return Subject{}, err
	}
	if id == nil {
		return Subject{}, invalid("err.nameRequired")
	}
	_, err = tx.Exec(`UPDATE subjects SET kept = 1 WHERE id = ?`, *id)
	return Subject{ID: *id, Name: name}, err
}

func deleteSubject(tx *sql.Tx, id int64) error {
	var used bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM entries WHERE subject_id = ?)`, id).Scan(&used); err != nil {
		return err
	}
	if used {
		return invalid("err.subjectUsed")
	}
	return changed(tx.Exec(`DELETE FROM subjects WHERE id = ?`, id))
}

// renameSubject merges into the existing subject when the new name is already taken: it is how
// "running" and "footing" become one. Trashed entries follow.
func renameSubject(tx *sql.Tx, id int64, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	if name == "" {
		return invalid("err.nameRequired")
	}
	var activity int64
	if err := tx.QueryRow(`SELECT activity_id FROM subjects WHERE id = ?`, id).Scan(&activity); err != nil {
		return notFound(err)
	}
	var other int64
	err = tx.QueryRow(`SELECT id FROM subjects WHERE activity_id = ? AND match_key = ? AND id <> ?`, activity, matchKey(name), id).Scan(&other)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.Exec(`UPDATE subjects SET name = ?, match_key = ? WHERE id = ?`, name, matchKey(name), id)
		return err
	case err != nil:
		return err
	}
	if _, err := tx.Exec(`UPDATE entries SET subject_id = ? WHERE subject_id = ?`, other, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE subjects SET kept = 1 WHERE id = ? AND EXISTS (SELECT 1 FROM subjects WHERE id = ? AND kept)`, other, id); err != nil {
		return err
	}
	_, err = tx.Exec(`DELETE FROM subjects WHERE id = ?`, id)
	return err
}

type SubjectStats struct {
	ID       int64  `json:"id,omitempty"`
	Name     string `json:"name"` // empty for sessions without a subject
	Sessions int    `json:"sessions"`
	Days     int    `json:"days"`
	Minutes  int    `json:"minutes"`
}

func subjectStats(q querier, activity int64, from, to Day) ([]SubjectStats, error) {
	return collect(q, func(r *sql.Rows) (s SubjectStats, err error) {
		err = r.Scan(&s.ID, &s.Name, &s.Sessions, &s.Days, &s.Minutes)
		return s, err
	}, `SELECT COALESCE(s.id, 0), COALESCE(s.name, ''), COUNT(*), COUNT(DISTINCT e.day), COALESCE(SUM(e.minutes), 0) AS m FROM entries e LEFT JOIN subjects s ON s.id = e.subject_id
		WHERE e.activity_id = ? AND e.day BETWEEN ? AND ? AND e.deleted_at IS NULL GROUP BY e.subject_id ORDER BY m DESC, COUNT(*) DESC`, activity, from, to)
}

// ---------------------------------------------------------------------------
// Tags of meals

type Tag struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
	// WholeDays: count the days when every meal carries the tag, or else those with at least one.
	WholeDays bool `json:"whole_days"`
	Color     int  `json:"color"`
	Meals     int  `json:"meals"`
}

// tags returns every tag in creation order, with the number of meals that carry it.
func tags(q querier) ([]Tag, error) {
	return collect(q, func(r *sql.Rows) (t Tag, err error) {
		err = r.Scan(&t.ID, &t.Name, &t.Meaning, &t.WholeDays, &t.Color, &t.Meals)
		return t, err
	}, `SELECT t.id, t.name, t.meaning, t.whole_days, t.color, COUNT(e.id) FROM tags t LEFT JOIN entry_tags et ON et.tag_id = t.id
		LEFT JOIN entries e ON e.id = et.entry_id AND e.deleted_at IS NULL GROUP BY t.id ORDER BY t.id`)
}

// checkTag cleans a name and a meaning; id is the tag being changed, 0 for a new one.
func checkTag(tx *sql.Tx, id int64, name, meaning string) (string, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return "", "", err
	}
	if name == "" {
		return "", "", invalid("err.nameRequired")
	}
	var other string
	err = tx.QueryRow(`SELECT name FROM tags WHERE match_key = ? AND id <> ?`, matchKey(name), id).Scan(&other)
	if err == nil {
		return "", "", invalid("err.activityExists", other)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	meaning, err = cleanText(meaning, maxText)
	return name, meaning, err
}

func createTag(tx *sql.Tx, name, meaning string) (Tag, error) {
	name, meaning, err := checkTag(tx, 0, name, meaning)
	if err != nil {
		return Tag{}, err
	}
	all, err := tags(tx)
	if err != nil {
		return Tag{}, err
	}
	used := make([]int, colorCount)
	for _, t := range all {
		used[t.Color%colorCount]++
	}
	color := slices.Index(used, slices.Min(used))
	res, err := tx.Exec(`INSERT INTO tags (name, match_key, meaning, color) VALUES (?, ?, ?, ?)`, name, matchKey(name), meaning, color)
	if err != nil {
		return Tag{}, err
	}
	id, err := res.LastInsertId()
	return Tag{ID: id, Name: name, Meaning: meaning, WholeDays: true, Color: color}, err
}

type tagPatch struct {
	Name      *string `json:"name"`
	Meaning   *string `json:"meaning"`
	WholeDays *bool   `json:"whole_days"`
	Color     *int    `json:"color"`
}

func updateTag(tx *sql.Tx, id int64, p tagPatch) error {
	var name, meaning string
	var whole bool
	var color int
	if err := tx.QueryRow(`SELECT name, meaning, whole_days, color FROM tags WHERE id = ?`, id).Scan(&name, &meaning, &whole, &color); err != nil {
		return notFound(err)
	}
	if p.Name != nil {
		name = *p.Name
	}
	if p.Meaning != nil {
		meaning = *p.Meaning
	}
	if p.WholeDays != nil {
		whole = *p.WholeDays
	}
	if p.Color != nil {
		if *p.Color < 0 || *p.Color >= colorCount {
			return invalid("err.badRequest")
		}
		color = *p.Color
	}
	name, meaning, err := checkTag(tx, id, name, meaning)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE tags SET name = ?, match_key = ?, meaning = ?, whole_days = ?, color = ? WHERE id = ?`, name, matchKey(name), meaning, whole, color, id)
	return err
}

// deleteTag takes the tag off every meal. The meals stay.
func deleteTag(tx *sql.Tx, id int64) error {
	return changed(tx.Exec(`DELETE FROM tags WHERE id = ?`, id))
}

// tagIDs finds existing tags by name. An unknown one is refused, with the list of those that exist:
// tags made up along the way would soon say the same thing in five words.
func tagIDs(q querier, names []string) ([]int64, error) {
	all, err := tags(q)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, name := range names {
		i := slices.IndexFunc(all, func(t Tag) bool { return matchKey(t.Name) == matchKey(name) })
		if i < 0 {
			var known []string
			for _, t := range all {
				known = append(known, t.Name)
			}
			return nil, invalid("err.unknownTag", name, strings.Join(known, ", "))
		}
		if !slices.Contains(ids, all[i].ID) {
			ids = append(ids, all[i].ID)
		}
	}
	return ids, nil
}

type TagStats struct {
	Name  string `json:"name"`
	Meals int    `json:"meals"`
}

// tagStats counts the meals of each tag, those without any included. A meal counts once per tag.
func tagStats(q querier, from, to Day) ([]TagStats, error) {
	return collect(q, func(r *sql.Rows) (t TagStats, err error) {
		err = r.Scan(&t.Name, &t.Meals)
		return t, err
	}, `SELECT t.name, COUNT(e.id) AS n FROM tags t LEFT JOIN entry_tags et ON et.tag_id = t.id
		LEFT JOIN entries e ON e.id = et.entry_id AND e.deleted_at IS NULL AND e.day BETWEEN ? AND ? GROUP BY t.id ORDER BY n DESC, t.id`, from, to)
}

// ---------------------------------------------------------------------------
// Entries

const (
	kindSession = "session"
	kindMeal    = "meal"
)

var slots = []string{"breakfast", "lunch", "dinner", "snack"}

var timeFormat = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

type EntryInput struct {
	Kind string `json:"kind"`
	Day  Day    `json:"day"`
	Time string `json:"time"`
	Note string `json:"note"`

	ActivityID int64  `json:"activity_id"`
	Subject    string `json:"subject"`
	Minutes    *int   `json:"minutes"`

	Slot      string   `json:"slot"`
	Menu      string   `json:"menu"`
	Calories  *int     `json:"calories"`
	Breakdown string   `json:"breakdown"`
	Tags      []string `json:"tags"`

	Bedtime  string `json:"bedtime"`
	WakeTime string `json:"wake_time"`
	Quality  string `json:"quality"`
}

type Entry struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	Day  Day    `json:"day"`
	Time string `json:"time,omitempty"`
	Note string `json:"note,omitempty"`

	ActivityID int64  `json:"activity_id,omitempty"`
	Activity   string `json:"activity,omitempty"`
	Subject    string `json:"subject,omitempty"`
	Minutes    *int   `json:"minutes,omitempty"`

	Slot      string   `json:"slot,omitempty"`
	Menu      string   `json:"menu,omitempty"`
	Calories  *int     `json:"estimated_calories,omitempty"`
	Breakdown string   `json:"breakdown,omitempty"`
	Tags      []string `json:"tags,omitempty"`

	Bedtime  string `json:"bedtime,omitempty"`
	WakeTime string `json:"wake_time,omitempty"`
	Quality  string `json:"quality,omitempty"`

	Source    string `json:"source"`
	DeletedAt *int64 `json:"deleted_at,omitempty"`
}

func (e Entry) input() EntryInput {
	return EntryInput{Kind: e.Kind, Day: e.Day, Time: e.Time, Note: e.Note, ActivityID: e.ActivityID, Subject: e.Subject, Minutes: e.Minutes,
		Slot: e.Slot, Menu: e.Menu, Calories: e.Calories, Breakdown: e.Breakdown, Tags: e.Tags,
		Bedtime: e.Bedtime, WakeTime: e.WakeTime, Quality: e.Quality}
}

// saveEntry creates the entry (id 0) or replaces it. newSubject says a subject was created.
func saveEntry(tx *sql.Tx, id int64, in EntryInput, source string) (e Entry, newSubject bool, err error) {
	var old Entry
	if id != 0 {
		if old, err = entryByID(tx, id); err != nil {
			return Entry{}, false, err
		}
		if old.DeletedAt != nil {
			return Entry{}, false, errNotFound
		}
	}
	if in.Day > today() {
		return Entry{}, false, invalid("err.future", in.Day.String(), today().String())
	}
	if in.Time = strings.TrimSpace(in.Time); in.Time != "" && !timeFormat.MatchString(in.Time) {
		return Entry{}, false, invalid("err.time", in.Time)
	}
	if in.Note, err = cleanText(in.Note, maxText); err != nil {
		return Entry{}, false, err
	}

	if in.Kind != kindNight {
		in.Bedtime, in.WakeTime, in.Quality = "", "", ""
	}
	var activity, subject *int64
	var slot *string
	switch in.Kind {
	case kindNight:
		if err := checkNight(tx, id, &in); err != nil {
			return Entry{}, false, err
		}
	case kindSession:
		a, err := findActivity(tx, in.ActivityID)
		if err != nil {
			return Entry{}, false, err
		}
		if a.Archived && old.ActivityID != a.ID {
			return Entry{}, false, invalid("err.archived", a.Name)
		}
		if in.Minutes != nil && (*in.Minutes < 1 || *in.Minutes > maxMinutes) {
			return Entry{}, false, invalid("err.minutes", maxMinutes)
		}
		if subject, newSubject, err = subjectID(tx, a.ID, in.Subject); err != nil {
			return Entry{}, false, err
		}
		activity, in.Menu, in.Calories, in.Breakdown, in.Tags = &a.ID, "", nil, "", nil
	case kindMeal:
		if !slices.Contains(slots, in.Slot) {
			return Entry{}, false, invalid("err.slot", in.Slot)
		}
		if in.Menu, err = cleanText(in.Menu, maxText); err != nil {
			return Entry{}, false, err
		}
		if in.Menu == "" {
			return Entry{}, false, invalid("err.menuRequired")
		}
		if in.Calories != nil && (*in.Calories < 0 || *in.Calories > maxCalories) {
			return Entry{}, false, invalid("err.calories", maxCalories)
		}
		if in.Breakdown, err = cleanText(in.Breakdown, maxBreakdown); err != nil {
			return Entry{}, false, err
		}
		slot, in.Minutes = &in.Slot, nil
	default:
		return Entry{}, false, invalid("err.badRequest")
	}

	tagged, err := tagIDs(tx, in.Tags)
	if err != nil {
		return Entry{}, false, err
	}

	t := nowMs()
	if id == 0 {
		res, err := tx.Exec(`INSERT INTO entries (kind, day, time, note, activity_id, subject_id, minutes, slot, menu, calories, breakdown, bedtime, wake_time, quality, source, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			in.Kind, in.Day, in.Time, in.Note, activity, subject, in.Minutes, slot, in.Menu, in.Calories, in.Breakdown, in.Bedtime, in.WakeTime, in.Quality, source, t, t)
		if err != nil {
			return Entry{}, false, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return Entry{}, false, err
		}
	} else if _, err := tx.Exec(`UPDATE entries SET kind = ?, day = ?, time = ?, note = ?, activity_id = ?, subject_id = ?, minutes = ?, slot = ?, menu = ?,
		calories = ?, breakdown = ?, bedtime = ?, wake_time = ?, quality = ?, updated_at = ? WHERE id = ?`,
		in.Kind, in.Day, in.Time, in.Note, activity, subject, in.Minutes, slot, in.Menu, in.Calories, in.Breakdown, in.Bedtime, in.WakeTime, in.Quality, t, id); err != nil {
		return Entry{}, false, err
	}
	if _, err := tx.Exec(`DELETE FROM entry_tags WHERE entry_id = ?`, id); err != nil {
		return Entry{}, false, err
	}
	for _, tag := range tagged {
		if _, err := tx.Exec(`INSERT INTO entry_tags (entry_id, tag_id) VALUES (?, ?)`, id, tag); err != nil {
			return Entry{}, false, err
		}
	}
	e, err = entryByID(tx, id)
	return e, newSubject, err
}

// checkNight validates a night and clears what does not apply to it.
func checkNight(tx *sql.Tx, id int64, in *EntryInput) error {
	*in = EntryInput{Kind: kindNight, Day: in.Day, Note: in.Note, Bedtime: strings.TrimSpace(in.Bedtime), WakeTime: strings.TrimSpace(in.WakeTime), Quality: in.Quality}
	for _, t := range []string{in.Bedtime, in.WakeTime} {
		if t != "" && !timeFormat.MatchString(t) {
			return invalid("err.time", t)
		}
	}
	if in.Quality != "" && !slices.Contains(qualities, in.Quality) {
		return invalid("err.quality", in.Quality)
	}
	if in.Bedtime+in.WakeTime+in.Quality == "" {
		return invalid("err.nightEmpty")
	}
	if n := sleepMinutes(in.Day, in.Bedtime, in.WakeTime); n != nil && *n > maxSleep {
		return invalid("err.nightLong", in.Bedtime, in.WakeTime)
	}
	return oneNight(tx, id, in.Day)
}

// oneNight refuses a second night on the same day.
func oneNight(tx *sql.Tx, id int64, day Day) error {
	var other int64
	err := tx.QueryRow(`SELECT id FROM entries WHERE kind = 'night' AND day = ? AND id <> ? AND deleted_at IS NULL`, day, id).Scan(&other)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	return invalid("err.nightExists", day.String(), other)
}

// deleteEntry puts the entry in the trash; it can be restored for 30 days.
func deleteEntry(tx *sql.Tx, id int64) (Entry, error) {
	res, err := tx.Exec(`UPDATE entries SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, nowMs(), id)
	if err := changed(res, err); err != nil {
		return Entry{}, err
	}
	return entryByID(tx, id)
}

func restoreEntry(tx *sql.Tx, id int64) (Entry, error) {
	if e, err := entryByID(tx, id); err != nil {
		return Entry{}, err
	} else if e.Kind == kindNight {
		if err := oneNight(tx, id, e.Day); err != nil {
			return Entry{}, err
		}
	}
	res, err := tx.Exec(`UPDATE entries SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL`, id)
	if err := changed(res, err); err != nil {
		return Entry{}, err
	}
	return entryByID(tx, id)
}

// emptyTrash removes what was deleted more than 30 days ago, then the subjects nothing uses,
// except those the owner keeps.
func emptyTrash(tx *sql.Tx) error {
	if _, err := tx.Exec(`DELETE FROM entries WHERE deleted_at < ?`, nowMs()-trashDays*24*3600*1000); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM subjects WHERE NOT kept AND NOT EXISTS (SELECT 1 FROM entries WHERE subject_id = subjects.id)`)
	return err
}

type entryFilter struct {
	From, To Day
	Kind     string
	Activity int64
	Trash    bool
	Limit    int
}

const entryColumns = `SELECT e.id, e.kind, e.day, e.time, e.note, COALESCE(e.activity_id, 0), COALESCE(a.name, ''), COALESCE(s.name, ''), e.minutes,
	COALESCE(e.slot, ''), e.menu, e.calories, e.breakdown, e.bedtime, e.wake_time, e.quality, e.source, e.deleted_at,
	(SELECT json_group_array(name) FROM (SELECT t.name FROM entry_tags et JOIN tags t ON t.id = et.tag_id WHERE et.entry_id = e.id ORDER BY t.id))
	FROM entries e LEFT JOIN activities a ON a.id = e.activity_id LEFT JOIN subjects s ON s.id = e.subject_id `

func scanEntry(r interface{ Scan(...any) error }) (e Entry, err error) {
	var names string
	err = r.Scan(&e.ID, &e.Kind, &e.Day, &e.Time, &e.Note, &e.ActivityID, &e.Activity, &e.Subject, &e.Minutes,
		&e.Slot, &e.Menu, &e.Calories, &e.Breakdown, &e.Bedtime, &e.WakeTime, &e.Quality, &e.Source, &e.DeletedAt, &names)
	if err == nil {
		err = json.Unmarshal([]byte(names), &e.Tags)
	}
	if e.Kind == kindNight {
		e.Minutes = sleepMinutes(e.Day, e.Bedtime, e.WakeTime)
	}
	return e, err
}

func entryByID(q querier, id int64) (Entry, error) {
	e, err := scanEntry(q.QueryRow(entryColumns+`WHERE e.id = ?`, id))
	return e, notFound(err)
}

// entries returns the latest day first; within a day, the night that opens it, sessions, then
// meals in the order they are eaten. Hours before 4 a.m. come last: they are the end of that day.
func entries(q querier, f entryFilter) ([]Entry, error) {
	where, args := `WHERE e.day BETWEEN ? AND ? AND e.deleted_at IS NULL`, []any{f.From, f.To}
	if f.Trash {
		where, args = `WHERE e.deleted_at IS NOT NULL`, nil
	}
	if f.Kind != "" {
		where, args = where+` AND e.kind = ?`, append(args, f.Kind)
	}
	if f.Activity != 0 {
		where, args = where+` AND e.activity_id = ?`, append(args, f.Activity)
	}
	order := ` ORDER BY e.day DESC, CASE e.kind WHEN 'night' THEN 1 WHEN 'session' THEN 2 ELSE 3 END, CASE e.slot WHEN 'breakfast' THEN 1 WHEN 'lunch' THEN 2 WHEN 'dinner' THEN 3 ELSE 4 END,
		CASE WHEN e.time = '' THEN 1 WHEN e.time < '04:00' THEN 2 ELSE 0 END, e.time, e.id`
	if f.Trash {
		order = ` ORDER BY e.deleted_at DESC`
	}
	if f.Limit > 0 {
		order, args = order+` LIMIT ?`, append(args, f.Limit)
	}
	return collect(q, func(r *sql.Rows) (Entry, error) { return scanEntry(r) }, entryColumns+where+order, args...)
}
