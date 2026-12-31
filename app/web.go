package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
)

//go:embed web/templates/*.html
var templatesFS embed.FS

//go:embed web/static
var staticFS embed.FS

type App struct {
	cfg        config
	db         *sql.DB
	tmpl       *template.Template
	static     map[string]staticFile
	setupToken string        // in the link that sets the first password; useless once there is one
	loginMin   time.Duration // a login takes at least this long, whatever its outcome
}

type staticFile struct {
	body        []byte
	ctype, etag string
}

func newApp(cfg config, db *sql.DB) *App {
	a := &App{cfg: cfg, db: db, static: map[string]staticFile{}, setupToken: randomToken(), loginMin: 800 * time.Millisecond,
		tmpl: template.Must(template.New("").Funcs(template.FuncMap{"t": T, "tf": tf, "lang": func() string { return lang }}).ParseFS(templatesFS, "web/templates/*.html"))}
	fs.WalkDir(staticFS, "web/static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := staticFS.ReadFile(p)
		if err != nil {
			return err
		}
		ctype := mime.TypeByExtension(path.Ext(p))
		if strings.HasSuffix(p, ".webmanifest") {
			ctype, body = "application/manifest+json", localizedManifest(body)
		}
		sum := sha256.Sum256(body)
		a.static[strings.TrimPrefix(p, "web")] = staticFile{body, ctype, `"` + hex.EncodeToString(sum[:8]) + `"`}
		return nil
	})
	return a
}

func localizedManifest(body []byte) []byte {
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		panic(err) // built into the binary
	}
	m["name"], m["short_name"], m["description"], m["lang"] = T("app.name"), T("app.name"), T("app.description"), lang
	body, _ = json.Marshal(m)
	return body
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /static/", a.serveStatic)
	mux.HandleFunc("GET /{$}", a.appPage)
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.loginPost)
	mux.HandleFunc("GET /setup/{token}", a.setupPage)
	mux.HandleFunc("POST /setup/{token}", a.setupPost)
	a.apiRoutes(mux)
	mux.Handle("/mcp", a.mcpHandler())
	return securityHeaders(mux)
}

// ---------------------------------------------------------------------------
// Middleware

// No inline style either: app.js sets computed widths and colors through the DOM (see paint).
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
	"manifest-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

const maxBody = 64 << 10

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store") // static files replace it
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// clientIP reads X-Forwarded-For only from a trusted proxy, and only its last value: the one that
// proxy added.
func clientIP(r *http.Request, trusted []string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !slices.Contains(trusted, host) {
		return host
	}
	xff := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if ip := net.ParseIP(strings.TrimSpace(xff[len(xff)-1])); ip != nil {
		return ip.String()
	}
	return host
}

// sameOrigin is one of the defences against CSRF, with SameSite cookies and the session's token.
func (a *App) sameOrigin(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return r.Header.Get("Origin") == a.cfg.Origin && (site == "" || site == "same-origin")
}

func (a *App) currentSession(w http.ResponseWriter, r *http.Request) (*session, error) {
	c, err := r.Cookie(a.cookieName(sessionCookie))
	if err != nil {
		return nil, errNotFound
	}
	s, touched, err := lookupSession(a.db, c.Value)
	if err == nil && touched {
		a.setSessionCookie(w, c.Value, s)
	}
	return s, err
}

const (
	sessionCookie = "__Host-habits"
	loginCookie   = "__Host-habits-login"
)

// Over plain HTTP browsers refuse __Host- cookies: the name loses its prefix, the cookie Secure.
func (a *App) cookieName(name string) string {
	if a.cfg.InsecureHTTP {
		return strings.TrimPrefix(name, "__Host-")
	}
	return name
}

func (a *App) setCookie(w http.ResponseWriter, name, value string, maxAge int, sameSite http.SameSite) {
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(name), Value: value, Path: "/", MaxAge: maxAge,
		Secure: !a.cfg.InsecureHTTP, HttpOnly: true, SameSite: sameSite})
}

// setSessionCookie: Lax, not Strict. An app installed on an iOS home screen opens through what the
// browser sees as a cross-site navigation: a Strict cookie would ask for the password every time.
func (a *App) setSessionCookie(w http.ResponseWriter, token string, s *session) {
	a.setCookie(w, sessionCookie, token, int((s.expiry()-nowMs())/1000), http.SameSiteLaxMode)
}

// ---------------------------------------------------------------------------
// Pages

func (a *App) healthz(w http.ResponseWriter, r *http.Request) {
	if err := a.db.PingContext(r.Context()); err != nil {
		http.Error(w, "db", http.StatusServiceUnavailable)
		return
	}
	io.WriteString(w, "ok\n")
}

func (a *App) serveStatic(w http.ResponseWriter, r *http.Request) {
	f, ok := a.static[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", f.etag)
	if r.Header.Get("If-None-Match") == f.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", f.ctype)
	w.Write(f.body)
}

func (a *App) render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := a.tmpl.ExecuteTemplate(w, name, data); err != nil {
		errorLog("template "+name, err)
	}
}

func (a *App) appPage(w http.ResponseWriter, r *http.Request) {
	s, err := a.currentSession(w, r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, "app.html", map[string]any{"CSRF": s.CSRF, "Messages": jsMessages()})
}

type formPage struct {
	Setup           bool
	Action          string
	CSRF, Error     string
	MinPasswordSize int
}

// form shows the login or the setup page with a fresh CSRF token (cookie and hidden field).
func (a *App) form(w http.ResponseWriter, status int, p formPage) {
	p.CSRF, p.MinPasswordSize = randomToken(), minPassword
	a.setCookie(w, loginCookie, p.CSRF, 3600, http.SameSiteStrictMode)
	a.render(w, status, "login.html", p)
}

// formOK checks where a login or setup form comes from; otherwise it explains and says no.
func (a *App) formOK(w http.ResponseWriter, r *http.Request, p formPage) bool {
	c, err := r.Cookie(a.cookieName(loginCookie))
	if a.sameOrigin(r) && err == nil && subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(c.Value)) == 1 {
		return true
	}
	p.Error = T("login.expired")
	if o := r.Header.Get("Origin"); o != "" && o != a.cfg.Origin {
		p.Error = T("login.wrongOrigin")
		slog.Warn(T("log.wrongOrigin"), "origin", o, "expected", a.cfg.Origin)
	}
	a.form(w, http.StatusForbidden, p)
	return false
}

func (a *App) openSession(w http.ResponseWriter, r *http.Request) {
	token, s, err := createSession(a.db)
	if err != nil {
		writeErr(w, err)
		return
	}
	a.setCookie(w, loginCookie, "", -1, http.SameSiteStrictMode)
	a.setSessionCookie(w, token, s)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, err := a.currentSession(w, r); err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	a.form(w, http.StatusOK, formPage{Action: "/login"})
}

// Slowed-down logins waiting at the same time; each keeps a connection open.
var slowLogins = make(chan struct{}, 16)

func (a *App) loginPost(w http.ResponseWriter, r *http.Request) {
	p := formPage{Action: "/login"}
	if !a.formOK(w, r, p) {
		return
	}
	ip := clientIP(r, a.cfg.TrustedProxies)
	ok, err := a.authenticate(w, r, ip, r.PostFormValue("password"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if !ok {
		p.Error = T("login.failed")
		a.form(w, http.StatusUnauthorized, p)
		return
	}
	slog.Info(T("log.loginOK"), "ip", ip)
	a.openSession(w, r)
}

func (a *App) authenticate(w http.ResponseWriter, r *http.Request, ip, password string) (bool, error) {
	_, lockedUntil, err := recentFailures(a.db, ipKey(ip))
	if err != nil {
		return false, err
	}
	failures, _, err := recentFailures(a.db, overallKey)
	if err != nil {
		return false, err
	}
	if wait := overallRule.delay(failures); wait > 0 {
		select {
		case slowLogins <- struct{}{}:
			defer func() { <-slowLogins }()
		default:
			return false, nil
		}
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(wait + 15*time.Second))
		select {
		case <-time.After(wait):
		case <-r.Context().Done():
			return false, r.Context().Err()
		}
	}
	start := time.Now()
	defer func() { time.Sleep(a.loginMin - time.Since(start)) }() // same duration, blocked or not
	if lockedUntil > nowMs() {
		logOnce(slog.Warn, T("log.loginBlocked"), "ip", ip)
		return false, nil
	}
	hash, err := setting(a.db, settingPassword)
	if err != nil {
		return false, err
	}
	ok := len(password) <= maxPassword && verifyPassword(hash, password)
	return ok, withTx(a.db, func(tx *sql.Tx) error {
		if ok {
			_, err := tx.Exec(`DELETE FROM login_attempts WHERE key IN (?, ?)`, ipKey(ip), overallKey)
			return err
		}
		slog.Warn(T("log.loginRefused"), "ip", ip)
		if err := recordFailure(tx, ipKey(ip), ipRule); err != nil {
			return err
		}
		return recordFailure(tx, overallKey, overallRule)
	})
}

// setupAllowed: the link in the logs works until there is a password.
func (a *App) setupAllowed(w http.ResponseWriter, r *http.Request) bool {
	hash, err := setting(a.db, settingPassword)
	if err != nil {
		writeErr(w, err)
		return false
	}
	if hash != "" || subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(a.setupToken)) != 1 {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return false
	}
	return true
}

func (a *App) setupPage(w http.ResponseWriter, r *http.Request) {
	if a.setupAllowed(w, r) {
		a.form(w, http.StatusOK, formPage{Setup: true, Action: r.URL.Path})
	}
}

func (a *App) setupPost(w http.ResponseWriter, r *http.Request) {
	p := formPage{Setup: true, Action: r.URL.Path}
	if !a.setupAllowed(w, r) || !a.formOK(w, r, p) {
		return
	}
	err := withTx(a.db, func(tx *sql.Tx) error { return setPassword(tx, r.PostFormValue("password")) })
	if inv := (invalidError{}); errors.As(err, &inv) {
		p.Error = inv.Error()
		a.form(w, http.StatusBadRequest, p)
		return
	} else if err != nil {
		writeErr(w, err)
		return
	}
	a.openSession(w, r)
}

// housekeeping runs at start and every hour.
func (a *App) housekeeping(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		n := nowMs()
		err := withTx(a.db, func(tx *sql.Tx) error {
			if _, err := tx.Exec(`DELETE FROM sessions WHERE last_seen_at < ? OR created_at < ?`, n-sessionIdle.Milliseconds(), n-sessionMax.Milliseconds()); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM login_attempts WHERE last_failure_at < ? AND locked_until < ?`, n-attemptsWindow.Milliseconds(), n); err != nil {
				return err
			}
			return emptyTrash(tx)
		})
		if err != nil {
			errorLog(T("log.housekeeping"), err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
