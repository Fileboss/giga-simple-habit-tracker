// giga-simple-habit-tracker: a personal journal of meals and activities, with its statistics and
// an MCP server. One binary, one SQLite file.
//
//	habits [serve]            web app and MCP server
//	habits password           new generated password, printed once; every session is closed
//	habits password --stdin   same, with the password read from standard input
//	habits backup [<file>]    consistent copy of the database (VACUUM INTO)
//	habits healthcheck        for Docker: the image has no shell
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // TZ works whatever the image or the system provides
)

var version = "dev" // set at build time

type config struct {
	Addr           string   // HABITS_ADDR
	DBPath         string   // HABITS_DB
	Origin         string   // HABITS_ORIGIN: the public URL, only origin accepted for writes
	TrustedProxies []string // HABITS_TRUSTED_PROXIES: addresses whose X-Forwarded-For is read
	InsecureHTTP   bool     // HABITS_INSECURE_HTTP: allow http:// on a trusted local network
}

func loadConfig() config {
	c := config{
		Addr:           env("HABITS_ADDR", ":5260"),
		DBPath:         env("HABITS_DB", "/data/habits.db"),
		Origin:         strings.TrimRight(os.Getenv("HABITS_ORIGIN"), "/"),
		TrustedProxies: []string{"127.0.0.1"},
		InsecureHTTP:   env("HABITS_INSECURE_HTTP", "false") == "true",
	}
	for ip := range strings.SplitSeq(os.Getenv("HABITS_TRUSTED_PROXIES"), ",") {
		if ip = strings.TrimSpace(ip); net.ParseIP(ip) != nil {
			c.TrustedProxies = append(c.TrustedProxies, ip)
		}
	}
	return c
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, T("cli.error"), err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if err := setLang(env("HABITS_LANG", defaultLang)); err != nil {
		return err
	}
	cfg := loadConfig()
	if len(args) == 0 {
		args = []string{"serve"}
	}
	switch cmd := strings.Join(args, " "); {
	case cmd == "serve":
		return serve(cfg)
	case cmd == "healthcheck":
		return healthcheck(cfg)
	case cmd == "password", cmd == "password --stdin":
		db, err := openDB(cfg.DBPath)
		if err != nil {
			return err
		}
		defer db.Close()
		return passwordCommand(db, os.Stdin, os.Stdout, len(args) == 2)
	case args[0] == "backup" && len(args) <= 2:
		dest := ""
		if len(args) == 2 {
			dest = args[1]
		}
		return backup(cfg.DBPath, dest, os.Stdout)
	default:
		return errors.New(T("cli.usage"))
	}
}

func passwordCommand(db *sql.DB, in io.Reader, out io.Writer, stdin bool) error {
	pw := randomToken()[:24]
	if stdin {
		b, err := io.ReadAll(io.LimitReader(in, maxPassword+2))
		if err != nil {
			return err
		}
		pw = strings.TrimRight(string(b), "\r\n")
	}
	if err := withTx(db, func(tx *sql.Tx) error { return setPassword(tx, pw) }); err != nil {
		return err
	}
	if stdin {
		fmt.Fprintln(out, T("cli.passwordSet"))
	} else {
		fmt.Fprintf(out, T("cli.passwordNew")+"\n", pw)
	}
	return nil
}

func backup(path, dest string, out io.Writer) error {
	db, err := openBackupSource(path)
	if err != nil {
		return err
	}
	defer db.Close()
	if dest == "" {
		dest = strings.TrimSuffix(path, ".db") + "-" + now().Format("20060102-150405") + ".db"
	}
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf(T("cli.backupExists"), dest)
	}
	if _, err := db.Exec(`VACUUM INTO ?`, dest); err != nil {
		return err
	}
	fmt.Fprintln(out, dest)
	return os.Chmod(dest, 0o600)
}

// checkOrigin: HTTPS, http://localhost (browsers accept Secure cookies there), or another http://
// address when it is explicitly asked for.
func checkOrigin(cfg config) error {
	u, err := url.Parse(cfg.Origin)
	if err != nil || u.Host == "" || u.User != nil || cfg.Origin != u.Scheme+"://"+u.Host {
		return errors.New(T("err.origin"))
	}
	switch {
	case u.Scheme == "https" && cfg.InsecureHTTP:
		return errors.New(T("err.insecureHTTPS"))
	case u.Scheme == "https", u.Scheme == "http" && (u.Hostname() == "localhost" || cfg.InsecureHTTP):
		return nil
	case u.Scheme == "http":
		return errors.New(T("err.originHTTP"))
	}
	return errors.New(T("err.origin"))
}

func serve(cfg config) error {
	if err := checkOrigin(cfg); err != nil {
		return err
	}
	db, err := openDB(cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()
	app := newApp(cfg, db)
	hash, err := setting(db, settingPassword)
	if err != nil {
		return err
	}
	if hash == "" {
		slog.Warn(T("log.setup"), "url", cfg.Origin+"/setup/"+app.setupToken)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second, // a slowed-down login extends its own
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go app.housekeeping(ctx)
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info(T("log.started"), "version", version, "addr", cfg.Addr, "origin", cfg.Origin, "lang", lang, "today", today(), "tz", time.Local)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

func healthcheck(cfg config) error {
	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return nil
}
