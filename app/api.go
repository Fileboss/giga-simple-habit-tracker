package main

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"
)

// The JSON API behind the web app. It is not a public API: agents use MCP (mcp.go).

func (a *App) apiRoutes(mux *http.ServeMux) {
	get := func(pattern string, h func(tx *sql.Tx, r *http.Request) (any, error)) {
		mux.HandleFunc("GET "+pattern, a.api(false, h))
	}
	write := func(pattern string, h func(tx *sql.Tx, r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, a.api(true, h))
	}
	get("/api/state", a.apiState)
	get("/api/stats", apiStats)
	get("/api/stats/meals", apiMealStats)
	get("/api/stats/sleep", apiSleepStats)
	get("/api/stats/activities/{id}", apiActivityStats)
	get("/api/stats/subjects/{id}", apiSubjectStats)
	get("/api/review", apiReview)
	get("/api/days", apiDays)
	get("/api/entries", apiEntries)
	write("POST /api/entries", apiSaveEntry)
	write("PUT /api/entries/{id}", apiSaveEntry)
	write("DELETE /api/entries/{id}", byID(func(tx *sql.Tx, id int64) error { _, err := deleteEntry(tx, id); return err }))
	write("POST /api/entries/{id}/restore", byID(func(tx *sql.Tx, id int64) error { _, err := restoreEntry(tx, id); return err }))
	write("POST /api/activities", apiCreateActivity)
	write("PATCH /api/activities/{id}", apiUpdateActivity)
	write("DELETE /api/activities/{id}", byID(deleteActivity))
	write("POST /api/subjects", apiAddSubject)
	write("PATCH /api/subjects/{id}", apiRenameSubject)
	write("DELETE /api/subjects/{id}", byID(deleteSubject))
	write("POST /api/tags", apiCreateTag)
	write("PATCH /api/tags/{id}", apiUpdateTag)
	write("DELETE /api/tags/{id}", byID(deleteTag))
	write("POST /api/token", apiNewToken)
	write("DELETE /api/token", func(tx *sql.Tx, _ *http.Request) (any, error) {
		return nil, deleteSettings(tx, settingToken, settingTokenDate)
	})
	mux.HandleFunc("POST /api/password", a.apiPassword)
	mux.HandleFunc("POST /api/logout", a.apiLogout)
	mux.HandleFunc("GET /api/export", a.apiExport)
}

// allowed checks the session and, for a write, where the request comes from.
func (a *App) allowed(w http.ResponseWriter, r *http.Request, write bool) *session {
	s, err := a.currentSession(w, r)
	switch {
	case errors.Is(err, errNotFound):
		writeJSON(w, http.StatusUnauthorized, apiError{T("err.session")})
	case err != nil:
		writeErr(w, err)
	case write && (!a.sameOrigin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.CSRF)) != 1):
		writeJSON(w, http.StatusForbidden, apiError{T("err.refused")})
	default:
		return s
	}
	return nil
}

// api runs a handler in a transaction, so that one response never mixes two states.
func (a *App) api(write bool, h func(tx *sql.Tx, r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.allowed(w, r, write) == nil {
			return
		}
		var out any
		err := withTx(a.db, func(tx *sql.Tx) (err error) {
			out, err = h(tx, r)
			return err
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// ---------------------------------------------------------------------------
// Reading requests, writing responses

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var inv invalidError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, errNotFound):
		writeJSON(w, http.StatusNotFound, apiError{T("err.notFound")})
	case errors.As(err, &inv):
		writeJSON(w, http.StatusBadRequest, apiError{inv.Error()})
	case errors.As(err, &tooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, apiError{T("err.badRequest")})
	case isStorageFull(err):
		errorLog(T("err.storageFull"), err)
		writeJSON(w, http.StatusInsufficientStorage, apiError{T("err.storageFull")})
	default:
		errorLog("request", err)
		writeJSON(w, http.StatusInternalServerError, apiError{T("err.internal")})
	}
}

func decode[R any](r *http.Request) (v R, err error) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		return v, invalid("err.badRequest")
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err = dec.Decode(&v); err != nil {
		var inv invalidError
		var tooLarge *http.MaxBytesError
		if errors.As(err, &inv) || errors.As(err, &tooLarge) {
			return v, err
		}
		return v, invalid("err.badRequest")
	}
	return v, nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errNotFound
	}
	return id, nil
}

func byID(fn func(tx *sql.Tx, id int64) error) func(*sql.Tx, *http.Request) (any, error) {
	return func(tx *sql.Tx, r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		return nil, fn(tx, id)
	}
}

// queryRange reads the period and the day it contains (?period=month&at=2026-12-31).
func queryRange(tx *sql.Tx, r *http.Request) (*ledger, PeriodRange, error) {
	p, err := parsePeriod(r.FormValue("period"))
	if err != nil {
		return nil, PeriodRange{}, err
	}
	at := today()
	if s := r.FormValue("at"); s != "" {
		if at, err = parseDay(s); err != nil {
			return nil, PeriodRange{}, err
		}
	}
	l, err := loadLedger(tx)
	if err != nil {
		return nil, PeriodRange{}, err
	}
	return l, l.rangeOf(p, at), nil
}

func queryDays(r *http.Request) (from, to Day, err error) {
	if from, err = parseDay(r.FormValue("from")); err != nil {
		return 0, 0, err
	}
	if to, err = parseDay(r.FormValue("to")); err != nil {
		return 0, 0, err
	}
	if to-from > 366 {
		return 0, 0, invalid("err.badRequest")
	}
	return from, to, nil
}

// ---------------------------------------------------------------------------
// Handlers

func (a *App) apiState(tx *sql.Tx, _ *http.Request) (any, error) {
	as, err := activities(tx)
	if err != nil {
		return nil, err
	}
	ts, err := tags(tx)
	if err != nil {
		return nil, err
	}
	l, err := loadLedger(tx)
	if err != nil {
		return nil, err
	}
	created, err := setting(tx, settingTokenDate)
	return map[string]any{"today": l.today, "first_day": l.first, "activities": as, "tags": ts, "token_created": created,
		"mcp_url": a.cfg.Origin + "/mcp", "version": version}, err
}

type statsResponse struct {
	PeriodRange
	Activities []ActivityStats `json:"activities"`
	Meals      MealStats       `json:"meals"`
	Tags       []TagStats      `json:"meal_tags"`
	Sleep      SleepStats      `json:"sleep"`
	Nights     []NightDay      `json:"nights,omitempty"`
	Calories   []CaloriePoint  `json:"calories,omitempty"`
}

// overview leaves out the archived activities that have nothing in the period.
func overview(tx *sql.Tx, l *ledger, r PeriodRange) (statsResponse, error) {
	out := statsResponse{PeriodRange: r, Activities: []ActivityStats{}, Meals: l.mealStats(r), Sleep: l.sleepStats(r)}
	as, err := activities(tx)
	for _, a := range as {
		if s := l.activity(a, r); !a.Archived || s.Sessions > 0 {
			out.Activities = append(out.Activities, s)
		}
	}
	if err != nil {
		return out, err
	}
	out.Tags, err = tagStats(tx, r.From, r.To)
	return out, err
}

func apiStats(tx *sql.Tx, r *http.Request) (any, error) {
	l, rg, err := queryRange(tx, r)
	if err != nil {
		return nil, err
	}
	out, err := overview(tx, l, rg)
	for i := range out.Activities {
		out.Activities[i].Trend = l.trend(out.Activities[i].ActivityID, rg, 12)
	}
	out.Calories, out.Nights = l.calorieDays(rg.Through-13, rg.Through), l.nightDays(rg.Through-13, rg.Through)
	return out, err
}

type activityResponse struct {
	PeriodRange
	Stats    ActivityStats  `json:"stats"`
	Subjects []SubjectStats `json:"subjects"`
}

func activityDetail(tx *sql.Tx, l *ledger, rg PeriodRange, a Activity) (activityResponse, error) {
	s, n := l.activity(a, rg), 12
	if rg.Period == Week {
		n = 20
	}
	s.Trend = l.trend(a.ID, rg, n)
	subjects, err := subjectStats(tx, a.ID, rg.From, rg.To)
	return activityResponse{rg, s, subjects}, err
}

func apiActivityStats(tx *sql.Tx, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	l, rg, err := queryRange(tx, r)
	if err != nil {
		return nil, err
	}
	a, err := findActivity(tx, id)
	if err != nil {
		return nil, err
	}
	return activityDetail(tx, l, rg, a)
}

// apiSubjectStats: one book, one game, one sport since the start, and its twelve last months.
func apiSubjectStats(tx *sql.Tx, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	as, err := activities(tx)
	if err != nil {
		return nil, err
	}
	l, err := subjectLedger(tx, id)
	if err != nil {
		return nil, err
	}
	for _, a := range as {
		for _, s := range a.Subjects {
			if s.ID != id {
				continue
			}
			last := l.today
			if s.LastDay != nil {
				last = *s.LastDay
			}
			return map[string]any{"activity_id": a.ID, "subject": s, "through": last, "trend": l.trend(0, l.rangeOf(Month, last), 12)}, nil
		}
	}
	return nil, errNotFound
}

func apiMealStats(tx *sql.Tx, r *http.Request) (any, error) {
	l, rg, err := queryRange(tx, r)
	if err != nil {
		return nil, err
	}
	out := struct {
		PeriodRange
		Stats  MealStats      `json:"stats"`
		Tags   []TagStats     `json:"tags"`
		Days   []CaloriePoint `json:"days,omitempty"`
		Months []CalorieMonth `json:"months,omitempty"`
	}{PeriodRange: rg, Stats: l.mealStats(rg)}
	if out.Tags, err = tagStats(tx, rg.From, rg.To); err != nil {
		return nil, err
	}
	switch rg.Period {
	case Year:
		out.Months = l.calorieMonths(rg)
	case Month:
		out.Days = l.calorieDays(rg.From, rg.To)
	default:
		out.Days = l.calorieDays(rg.Through-27, rg.Through) // a week alone says little
	}
	return out, nil
}

func apiSleepStats(tx *sql.Tx, r *http.Request) (any, error) {
	l, rg, err := queryRange(tx, r)
	if err != nil {
		return nil, err
	}
	out := struct {
		PeriodRange
		Stats  SleepStats   `json:"stats"`
		Days   []NightDay   `json:"days,omitempty"`
		Months []SleepMonth `json:"months,omitempty"`
	}{PeriodRange: rg, Stats: l.sleepStats(rg)}
	switch rg.Period {
	case Year:
		out.Months = l.sleepMonths(rg)
	case Month:
		out.Days = l.nightDays(rg.From, rg.To)
	default:
		out.Days = l.nightDays(rg.Through-27, rg.Through)
	}
	return out, nil
}

func apiReview(tx *sql.Tx, r *http.Request) (any, error) {
	at := today()
	if s := r.FormValue("at"); s != "" {
		var err error
		if at, err = parseDay(s); err != nil {
			return nil, err
		}
	}
	return yearReview(tx, at)
}

type daySession struct {
	ActivityID int64  `json:"activity_id"`
	Subject    string `json:"subject,omitempty"`
	Minutes    *int   `json:"minutes,omitempty"`
}

type daySummary struct {
	Day      Day          `json:"day"`
	Sessions []daySession `json:"sessions,omitempty"`
	Meals    int          `json:"meals,omitempty"`
	Calories int          `json:"calories,omitempty"`
	Counted  bool         `json:"counted,omitempty"`
	Night    *Night       `json:"night,omitempty"`
}

// apiDays feeds the calendars: the days that hold something, latest first.
func apiDays(tx *sql.Tx, r *http.Request) (any, error) {
	from, to, err := queryDays(r)
	if err != nil {
		return nil, err
	}
	l, err := loadLedger(tx)
	if err != nil {
		return nil, err
	}
	es, err := entries(tx, entryFilter{From: from, To: to})
	if err != nil {
		return nil, err
	}
	out := []daySummary{}
	for _, e := range es {
		if len(out) == 0 || out[len(out)-1].Day != e.Day {
			m := l.meals[e.Day]
			out = append(out, daySummary{Day: e.Day, Meals: m.Meals, Calories: m.Calories, Counted: l.counted(e.Day)})
		}
		d := &out[len(out)-1]
		switch e.Kind {
		case kindSession:
			d.Sessions = append(d.Sessions, daySession{e.ActivityID, e.Subject, e.Minutes})
		case kindNight:
			d.Night = &Night{e.Bedtime, e.WakeTime, e.Quality, e.Minutes}
		}
	}
	return out, nil
}

func apiEntries(tx *sql.Tx, r *http.Request) (any, error) {
	if r.FormValue("trash") != "" {
		return entries(tx, entryFilter{Trash: true, Limit: 200})
	}
	from, to, err := queryDays(r)
	if err != nil {
		return nil, err
	}
	return entries(tx, entryFilter{From: from, To: to})
}

func apiSaveEntry(tx *sql.Tx, r *http.Request) (any, error) {
	var id int64
	var err error
	if r.Method == http.MethodPut {
		if id, err = pathID(r); err != nil {
			return nil, err
		}
	}
	in, err := decode[EntryInput](r)
	if err != nil {
		return nil, err
	}
	e, _, err := saveEntry(tx, id, in, "web")
	return e, err
}

func apiCreateActivity(tx *sql.Tx, r *http.Request) (any, error) {
	in, err := decode[struct {
		Name string `json:"name"`
	}](r)
	if err != nil {
		return nil, err
	}
	return createActivity(tx, in.Name)
}

func apiUpdateActivity(tx *sql.Tx, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	p, err := decode[activityPatch](r)
	if err != nil {
		return nil, err
	}
	return nil, updateActivity(tx, id, p)
}

func apiAddSubject(tx *sql.Tx, r *http.Request) (any, error) {
	in, err := decode[struct {
		ActivityID int64  `json:"activity_id"`
		Name       string `json:"name"`
	}](r)
	if err != nil {
		return nil, err
	}
	return keepSubject(tx, in.ActivityID, in.Name)
}

func apiRenameSubject(tx *sql.Tx, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	in, err := decode[struct {
		Name string `json:"name"`
	}](r)
	if err != nil {
		return nil, err
	}
	return nil, renameSubject(tx, id, in.Name)
}

func apiCreateTag(tx *sql.Tx, r *http.Request) (any, error) {
	in, err := decode[struct {
		Name string `json:"name"`
	}](r)
	if err != nil {
		return nil, err
	}
	return createTag(tx, in.Name, "")
}

func apiUpdateTag(tx *sql.Tx, r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	p, err := decode[tagPatch](r)
	if err != nil {
		return nil, err
	}
	return nil, updateTag(tx, id, p)
}

func apiNewToken(tx *sql.Tx, _ *http.Request) (any, error) {
	token, err := newMCPToken(tx)
	return map[string]string{"token": token}, err
}

func (a *App) apiPassword(w http.ResponseWriter, r *http.Request) {
	if a.allowed(w, r, true) == nil {
		return
	}
	in, err := decode[struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}](r)
	if err != nil {
		writeErr(w, err)
		return
	}
	// The same limits as a login: a stolen session must not allow guessing the password.
	ok, err := a.authenticate(w, r, clientIP(r, a.cfg.TrustedProxies), in.Current)
	if err == nil && !ok {
		err = invalid("login.failed")
	}
	if err == nil {
		err = withTx(a.db, func(tx *sql.Tx) error { return setPassword(tx, in.New) })
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nil) // every session is closed, this one too
}

func (a *App) apiLogout(w http.ResponseWriter, r *http.Request) {
	s := a.allowed(w, r, true)
	if s == nil {
		return
	}
	if _, err := a.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, s.Hash); err != nil {
		writeErr(w, err)
		return
	}
	a.setCookie(w, sessionCookie, "", -1, http.SameSiteLaxMode)
	writeJSON(w, http.StatusOK, nil)
}

func (a *App) apiExport(w http.ResponseWriter, r *http.Request) {
	if a.allowed(w, r, false) == nil {
		return
	}
	out := struct {
		Format     string     `json:"format"`
		Version    int        `json:"version"`
		ExportedAt string     `json:"exported_at"`
		Activities []Activity `json:"activities"`
		Tags       []Tag      `json:"tags"`
		Entries    []Entry    `json:"entries"`
	}{Format: "giga-simple-habit-tracker", Version: 1, ExportedAt: now().UTC().Format(time.RFC3339)}
	err := withTx(a.db, func(tx *sql.Tx) (err error) {
		if out.Activities, err = activities(tx); err != nil {
			return err
		}
		if out.Tags, err = tags(tx); err != nil {
			return err
		}
		out.Entries, err = entries(tx, entryFilter{To: today()})
		return err
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="habits-`+today().String()+`.json"`)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(out)
}
