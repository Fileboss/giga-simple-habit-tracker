package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The MCP server: how the agent writes in the journal and reads it. The descriptions below are
// part of the product: they are what makes the agent estimate calories before logging a meal, ask
// before creating an activity, and notice duplicates.

const mcpInstructions = `This is the owner's personal journal: the meals they ate, how they slept, the sessions they spent on their activities (sport, music, reading, films, video games, social life...), and their sick days. It records what was actually done, never plans.

- Call get_journal first: it gives today's date, the activities and the subjects already in use.
- A day ends at 4 a.m.: something done at 1 a.m. belongs to the day before. An entry already dated the 30th at 01:10 is right: it happened in the night from the 30th to the 31st.
- Log what the owner tells you and nothing else. Never invent a duration, a time or a session; leave the field out when they did not say. One exception: for a film watched to the end, use its running time if you are sure of it, and tell the owner you did.
- Reuse existing subjects ("running") rather than creating near-duplicates ("jogging"). For a book, a film or a game, the subject is its title: look it up with find_subjects, and use the full title when it is new.
- A night of sleep belongs to the day they woke up: "last night" is today's entry. Log it with log_night, giving only what they said; bedtime, wake time and quality may each be missing, and there is one night per day.
- When they went out or saw people (a bar, a restaurant, the cinema with friends, a family dinner), also log it in their activity for social life: the kind of outing as the subject, who and what in the note. The same moment is then two entries, such as a film and an outing: give the duration to the film only, never to both. Something done alone is not social life; ask when you cannot tell.
- When they are ill, log one entry a day in their activity for sick days, the illness or main symptom as the subject and the rest in the note, without a duration. For "ill since Monday", one entry for each day. Never assume that an illness goes on: only log the days they tell you about.
- For a meal, work out the calories yourself, food by food, before calling log_meal. The app does no calculation.
- Tag each meal with every tag of get_journal that applies, judging by its meaning, the menu and what the owner says. This is the one thing you deduce without being told; do not ask about it. Leave out a tag you have no reason to believe.
- After logging, look at other_entries_that_day. If the same thing was already there, tell the owner and delete the duplicate you just added.
- Write menus, subjects and notes in the owner's language.`

func (a *App) mcpHandler() http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "giga-simple-habit-tracker", Version: version},
		&mcp.ServerOptions{Instructions: mcpInstructions, Capabilities: &mcp.ServerCapabilities{}})
	read := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)}
	add := &mcp.ToolAnnotations{DestructiveHint: new(bool), OpenWorldHint: new(bool)}
	change := &mcp.ToolAnnotations{IdempotentHint: true, OpenWorldHint: new(bool)}

	tool(a, s, "get_journal", "Today's date, the activities with their subjects, the tags for meals with their meaning, and what is already logged today. Call it before anything else.", read, mcpJournal)
	tool(a, s, "log_session", "Log one session of an activity the owner did. Two different subjects are two sessions.", add, mcpLogSession)
	tool(a, s, "log_meal", "Log one meal or snack. First estimate the weight and calories of each food in the menu, add them up, then call this with the total and the working. "+
		"When a portion is not given, assume an ordinary one and say so in the breakdown.", add, mcpLogMeal)
	tool(a, s, "log_night", "Log how the owner slept, as they tell it: when they went to bed, when they woke up, and whether it was a good, average or bad night. Leave out what they did not say.", add, mcpLogNight)
	tool(a, s, "update_entry", "Correct an entry. Only the fields given are changed. When the menu changes, calories must be worked out again.", change, mcpUpdateEntry)
	tool(a, s, "delete_entry", "Delete an entry. It can be restored for 30 days.", change, mcpDeleteEntry)
	tool(a, s, "restore_entry", "Restore a deleted entry.", change, mcpRestoreEntry)
	tool(a, s, "list_entries", "List entries between two days, latest first.", read, mcpListEntries)
	tool(a, s, "find_subjects", "Search the titles and subjects already in the journal, with the sessions and minutes spent on each since the start. "+
		"Use it before logging a book, a film or a game, to reuse its exact title, and to answer questions such as how long the owner has spent on one.", read, mcpFindSubjects)
	tool(a, s, "get_stats", "Statistics of a week, a month or a year: sessions and time per activity, compared with the owner's usual pace at the same stage of the previous periods, average estimated calories, number of meals per tag, and sleep. "+
		"Name an activity to also get the split by subject and the trend.", read, mcpStats)
	tool(a, s, "get_year_review", "A year in figures, compared with the year before at the same date: days entirely vegetarian or with a restaurant meal (every tag), number of different books, films and games, time spent, sleep, longest runs, average calories by weekday, most frequent menus. "+
		"Use it for questions about a whole year.", read, mcpYearReview)
	tool(a, s, "create_activity", "Create a new activity. Only after the owner has explicitly agreed: activities structure all their statistics.", add, mcpCreateActivity)

	tool(a, s, "create_tag", "Create a new tag for meals. Only after the owner has explicitly agreed, with their own meaning of it.", add, mcpCreateTag)

	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: maxBody,
		// This protection refuses a local reverse proxy that keeps the public Host. DNS rebinding
		// gains nothing here: every request must carry the token, which no browser holds.
		DisableLocalhostProtection: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		ok, err := validMCPToken(a.db, token)
		if err != nil {
			writeErr(w, err)
			return
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, apiError{T("err.token")})
			return
		}
		h.ServeHTTP(w, r)
	})
}

// tool registers a tool whose handler runs in a transaction.
func tool[In any](a *App, s *mcp.Server, name, description string, hints *mcp.ToolAnnotations, h func(tx *sql.Tx, in In) (any, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: description, Annotations: hints},
		func(_ context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			var out any
			err := withTx(a.db, func(tx *sql.Tx) (err error) {
				out, err = h(tx, in)
				return err
			})
			var inv invalidError
			switch {
			case err == nil:
				return nil, out, nil
			case errors.Is(err, errNotFound):
				return nil, nil, errors.New(T("err.notFound"))
			case errors.As(err, &inv):
				return nil, nil, inv
			case isStorageFull(err):
				return nil, nil, errors.New(T("err.storageFull"))
			}
			errorLog("mcp "+name, err)
			return nil, nil, errors.New(T("err.internal"))
		})
}

// ---------------------------------------------------------------------------
// Reading

type journalActivity struct {
	Name     string   `json:"name"`
	Subjects []string `json:"subjects"`
}

type journalTag struct {
	Name    string `json:"name"`
	Meaning string `json:"meaning,omitempty"`
}

func mcpJournal(tx *sql.Tx, _ struct{}) (any, error) {
	as, err := activities(tx)
	if err != nil {
		return nil, err
	}
	d := today()
	es, err := entries(tx, entryFilter{From: d, To: d})
	if err != nil {
		return nil, err
	}
	list := []journalActivity{}
	for _, a := range as {
		if !a.Archived {
			list = append(list, journalActivity{a.Name, subjectNames(a)})
		}
	}
	ts, err := tags(tx)
	if err != nil {
		return nil, err
	}
	meanings := []journalTag{}
	for _, t := range ts {
		meanings = append(meanings, journalTag{t.Name, t.Meaning})
	}
	return map[string]any{"today": d, "weekday": d.date().Weekday().String(), "local_time": now().Format("15:04"), "activities": list, "meal_tags": meanings, "entries_today": es}, nil
}

// subjectNames: the most used ones; a reader may have hundreds of books.
func subjectNames(a Activity) []string {
	names := []string{}
	for _, s := range a.Subjects[:min(len(a.Subjects), 40)] {
		names = append(names, s.Name)
	}
	return names
}

type foundSubject struct {
	Activity string `json:"activity"`
	Subject
}

func mcpFindSubjects(tx *sql.Tx, in struct {
	Search   string `json:"search,omitempty" jsonschema:"words of the title, in any order; case and accents do not matter. Everything when empty."`
	Activity string `json:"activity,omitempty" jsonschema:"only this activity"`
}) (any, error) {
	const limit = 50
	as, err := activities(tx)
	if err != nil {
		return nil, err
	}
	if in.Activity != "" {
		a, err := activityByName(tx, in.Activity)
		if err != nil {
			return nil, err
		}
		as = []Activity{a}
	}
	found := []foundSubject{}
	for _, a := range as {
		for _, s := range a.Subjects {
			if s.matches(in.Search) {
				found = append(found, foundSubject{a.Name, s})
			}
		}
	}
	return map[string]any{"subjects": found[:min(len(found), limit)], "truncated": len(found) > limit}, nil
}

func mcpListEntries(tx *sql.Tx, in struct {
	From     string `json:"from" jsonschema:"first day, YYYY-MM-DD"`
	To       string `json:"to,omitempty" jsonschema:"last day, YYYY-MM-DD; today by default"`
	Kind     string `json:"kind,omitempty" jsonschema:"session, meal or night; everything by default"`
	Activity string `json:"activity,omitempty" jsonschema:"only this activity"`
}) (any, error) {
	const limit = 200
	from, err := parseDay(in.From)
	if err != nil {
		return nil, err
	}
	to, err := dayOrToday(in.To)
	if err != nil {
		return nil, err
	}
	f := entryFilter{From: from, To: to, Kind: in.Kind, Limit: limit + 1}
	if in.Activity != "" {
		a, err := activityByName(tx, in.Activity)
		if err != nil {
			return nil, err
		}
		f.Activity = a.ID
	}
	es, err := entries(tx, f)
	return map[string]any{"today": today(), "entries": es[:min(len(es), limit)], "truncated": len(es) > limit}, err
}

func mcpStats(tx *sql.Tx, in struct {
	Period   string `json:"period,omitempty" jsonschema:"week, month or year; week by default. Weeks start on Monday."`
	Day      string `json:"day,omitempty" jsonschema:"any day of the period, YYYY-MM-DD; today by default"`
	Activity string `json:"activity,omitempty" jsonschema:"detail of this activity"`
}) (any, error) {
	p, err := parsePeriod(in.Period)
	if err != nil {
		return nil, err
	}
	at, err := dayOrToday(in.Day)
	if err != nil {
		return nil, err
	}
	l, err := loadLedger(tx)
	if err != nil {
		return nil, err
	}
	rg := l.rangeOf(p, at)
	if in.Activity == "" {
		return overview(tx, l, rg)
	}
	a, err := activityByName(tx, in.Activity)
	if err != nil {
		return nil, err
	}
	return activityDetail(tx, l, rg, a)
}

func mcpYearReview(tx *sql.Tx, in struct {
	Year int `json:"year,omitempty" jsonschema:"this year by default"`
}) (any, error) {
	at := today()
	if in.Year != 0 {
		if in.Year < 1970 || in.Year > at.date().Year() {
			return nil, invalid("err.badRequest")
		}
		at = min(at, newDay(in.Year, 12, 31))
	}
	return yearReview(tx, at)
}

// ---------------------------------------------------------------------------
// Writing

func dayOrToday(s string) (Day, error) {
	if s == "" {
		return today(), nil
	}
	return parseDay(s)
}

type logged_ struct {
	Today         Day      `json:"today"`
	Entry         Entry    `json:"entry"`
	NewSubject    bool     `json:"new_subject,omitempty"`
	OtherSubjects []string `json:"other_subjects,omitempty"` // to catch "jogging" created next to "running"
	Others        []Entry  `json:"other_entries_that_day"`
}

func mcpSave(tx *sql.Tx, id int64, in EntryInput) (any, error) {
	e, newSubject, err := saveEntry(tx, id, in, "agent")
	if err != nil {
		return nil, err
	}
	out := logged_{Today: today(), Entry: e, NewSubject: newSubject}
	if newSubject {
		a, err := findActivity(tx, e.ActivityID)
		if err != nil {
			return nil, err
		}
		out.OtherSubjects = slices.DeleteFunc(subjectNames(a), func(s string) bool { return s == e.Subject })
	}
	if out.Others, err = entries(tx, entryFilter{From: e.Day, To: e.Day}); err != nil {
		return nil, err
	}
	out.Others = slices.DeleteFunc(out.Others, func(o Entry) bool { return o.ID == e.ID })
	return out, nil
}

func mcpLogSession(tx *sql.Tx, in struct {
	Activity string `json:"activity" jsonschema:"name of an existing activity, such as Sport"`
	Subject  string `json:"subject,omitempty" jsonschema:"what it was about, in a word or a title: running, guitar, Dune, Age of Empires II. Reuse an existing subject when there is one."`
	Minutes  *int   `json:"minutes,omitempty" jsonschema:"duration in minutes; leave out when unknown"`
	Day      string `json:"day,omitempty" jsonschema:"YYYY-MM-DD; today by default, never in the future"`
	Time     string `json:"time,omitempty" jsonschema:"start time HH:MM; leave out when unknown"`
	Note     string `json:"note,omitempty" jsonschema:"anything else worth keeping: distance, feeling, pieces played"`
}) (any, error) {
	a, err := activityByName(tx, in.Activity)
	if err != nil {
		return nil, err
	}
	d, err := dayOrToday(in.Day)
	if err != nil {
		return nil, err
	}
	return mcpSave(tx, 0, EntryInput{Kind: kindSession, Day: d, Time: in.Time, Note: in.Note, ActivityID: a.ID, Subject: in.Subject, Minutes: in.Minutes})
}

func mcpLogMeal(tx *sql.Tx, in struct {
	Slot      string   `json:"slot" jsonschema:"breakfast, lunch, dinner or snack"`
	Menu      string   `json:"menu" jsonschema:"what was eaten and drunk, in the owner's words"`
	Calories  int      `json:"estimated_calories" jsonschema:"total in kcal, the sum of the breakdown"`
	Breakdown string   `json:"breakdown" jsonschema:"the working, food by food, such as: pasta 120 g: 430, pesto 45 g: 230"`
	Tags      []string `json:"tags" jsonschema:"every existing tag that applies, by name; an empty list when none does"`
	Day       string   `json:"day,omitempty" jsonschema:"YYYY-MM-DD; today by default, never in the future"`
	Time      string   `json:"time,omitempty" jsonschema:"HH:MM; leave out when unknown"`
	Note      string   `json:"note,omitempty"`
}) (any, error) {
	if strings.TrimSpace(in.Breakdown) == "" {
		return nil, invalid("err.breakdownRequired")
	}
	d, err := dayOrToday(in.Day)
	if err != nil {
		return nil, err
	}
	return mcpSave(tx, 0, EntryInput{Kind: kindMeal, Day: d, Time: in.Time, Note: in.Note, Slot: in.Slot, Menu: in.Menu, Calories: &in.Calories, Breakdown: in.Breakdown, Tags: in.Tags})
}

func mcpLogNight(tx *sql.Tx, in struct {
	Day      string `json:"day,omitempty" jsonschema:"the day they woke up, YYYY-MM-DD; today by default, which is right for last night"`
	Bedtime  string `json:"bedtime,omitempty" jsonschema:"HH:MM, such as 23:30 or 01:15"`
	WakeTime string `json:"wake_time,omitempty" jsonschema:"HH:MM"`
	Quality  string `json:"quality,omitempty" jsonschema:"good, average or bad"`
	Note     string `json:"note,omitempty" jsonschema:"anything else they said about it"`
}) (any, error) {
	d, err := dayOrToday(in.Day)
	if err != nil {
		return nil, err
	}
	return mcpSave(tx, 0, EntryInput{Kind: kindNight, Day: d, Note: in.Note, Bedtime: in.Bedtime, WakeTime: in.WakeTime, Quality: in.Quality})
}

func mcpUpdateEntry(tx *sql.Tx, in struct {
	ID        int64     `json:"id"`
	Day       *string   `json:"day,omitempty" jsonschema:"YYYY-MM-DD"`
	Time      *string   `json:"time,omitempty" jsonschema:"HH:MM, or an empty string to clear it"`
	Note      *string   `json:"note,omitempty"`
	Activity  *string   `json:"activity,omitempty" jsonschema:"sessions only"`
	Subject   *string   `json:"subject,omitempty" jsonschema:"sessions only"`
	Minutes   *int      `json:"minutes,omitempty" jsonschema:"sessions only; 0 clears it"`
	Slot      *string   `json:"slot,omitempty" jsonschema:"meals only"`
	Menu      *string   `json:"menu,omitempty" jsonschema:"meals only"`
	Calories  *int      `json:"estimated_calories,omitempty" jsonschema:"meals only"`
	Breakdown *string   `json:"breakdown,omitempty" jsonschema:"meals only"`
	Tags      *[]string `json:"tags,omitempty" jsonschema:"meals only; replaces all the tags. Review them when the menu changes."`
	Bedtime   *string   `json:"bedtime,omitempty" jsonschema:"nights only, HH:MM, or an empty string to clear it"`
	WakeTime  *string   `json:"wake_time,omitempty" jsonschema:"nights only, HH:MM, or an empty string to clear it"`
	Quality   *string   `json:"quality,omitempty" jsonschema:"nights only: good, average or bad, or an empty string to clear it"`
}) (any, error) {
	e, err := entryByID(tx, in.ID)
	if err != nil {
		return nil, err
	}
	session := in.Activity != nil || in.Subject != nil || in.Minutes != nil
	meal := in.Slot != nil || in.Menu != nil || in.Calories != nil || in.Breakdown != nil || in.Tags != nil
	night := in.Bedtime != nil || in.WakeTime != nil || in.Quality != nil
	if session && e.Kind != kindSession || meal && e.Kind != kindMeal || night && e.Kind != kindNight || in.Time != nil && e.Kind == kindNight {
		return nil, invalid("err.otherKind", e.Kind)
	}
	if in.Menu != nil && *in.Menu != e.Menu && (in.Calories == nil || in.Breakdown == nil) {
		return nil, invalid("err.breakdownRequired")
	}
	n := e.input()
	if in.Day != nil {
		if n.Day, err = parseDay(*in.Day); err != nil {
			return nil, err
		}
	}
	if in.Activity != nil {
		a, err := activityByName(tx, *in.Activity)
		if err != nil {
			return nil, err
		}
		n.ActivityID = a.ID
	}
	for _, f := range []struct{ to, from *string }{{&n.Time, in.Time}, {&n.Note, in.Note}, {&n.Subject, in.Subject}, {&n.Slot, in.Slot}, {&n.Menu, in.Menu}, {&n.Breakdown, in.Breakdown},
		{&n.Bedtime, in.Bedtime}, {&n.WakeTime, in.WakeTime}, {&n.Quality, in.Quality}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if in.Minutes != nil {
		if n.Minutes = in.Minutes; *in.Minutes == 0 {
			n.Minutes = nil
		}
	}
	if in.Calories != nil {
		n.Calories = in.Calories
	}
	if in.Tags != nil {
		n.Tags = *in.Tags
	}
	return mcpSave(tx, e.ID, n)
}

type entryRef struct {
	ID int64 `json:"id"`
}

func mcpDeleteEntry(tx *sql.Tx, in entryRef) (any, error) {
	e, err := deleteEntry(tx, in.ID)
	return map[string]any{"deleted": e}, err
}

func mcpRestoreEntry(tx *sql.Tx, in entryRef) (any, error) {
	e, err := restoreEntry(tx, in.ID)
	return map[string]any{"restored": e}, err
}

func mcpCreateActivity(tx *sql.Tx, in struct {
	Name string `json:"name"`
}) (any, error) {
	a, err := createActivity(tx, in.Name)
	return map[string]any{"created": a.Name}, err
}

func mcpCreateTag(tx *sql.Tx, in struct {
	Name    string `json:"name"`
	Meaning string `json:"meaning" jsonschema:"when it applies, precise enough to decide from a menu"`
}) (any, error) {
	t, err := createTag(tx, in.Name, in.Meaning)
	return map[string]any{"created": journalTag{t.Name, t.Meaning}}, err
}
