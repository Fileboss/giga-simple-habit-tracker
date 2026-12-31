package main

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"sort"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// The database stops at 50 MiB (pages of 4 KiB): writes are then refused, reads go on, and the
// disk of a host shared with other services cannot be filled. Ten years of entries take about 5.
var dbMaxPages = 50 << 20 / 4096

func isStorageFull(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_FULL
}

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

func openDB(path string) (*sql.DB, error) {
	q := url.Values{}
	for _, p := range []string{"journal_mode(WAL)", "foreign_keys(1)", "busy_timeout(10000)",
		"synchronous(NORMAL)", "temp_store(MEMORY)", "cache_size(-2000)", fmt.Sprintf("max_page_count(%d)", dbMaxPages)} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// One person: a single connection is enough, serialises writes and keeps memory low.
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// migrate applies the numbered migrations built into the binary, tracked by PRAGMA user_version.
func migrate(db *sql.DB) error {
	names, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(names) {
		return fmt.Errorf(T("err.newerDB"), version, len(names))
	}
	if version == len(names) {
		return nil
	}
	// All or nothing. The first content comes last: it is written by today's code, for today's tables.
	return withTx(db, func(tx *sql.Tx) error {
		for _, name := range names[version:] {
			body, err := migrationsFS.ReadFile(name)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(string(body)); err != nil {
				return fmt.Errorf("migration %s: %w", name, err)
			}
		}
		for i := version; i < len(names); i++ {
			if err := firstContent(tx, i); err != nil {
				return err
			}
		}
		_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(names)))
		return err
	})
}

// firstContent adds what the owner starts with, in the language of the instance, for one migration.
func firstContent(tx *sql.Tx, migration int) error {
	switch migration {
	case 0:
		for _, key := range []string{"activity.sport", "activity.music", "activity.reading", "activity.films", "activity.games"} {
			if _, err := createActivity(tx, T(key)); err != nil {
				return err
			}
		}
	case 1:
		for _, key := range []string{"tag.vegetarian", "tag.vegan", "tag.healthy", "tag.restaurant"} {
			if _, err := createTag(tx, T(key), T(key+".meaning")); err != nil {
				return err
			}
		}
	case 2:
		for _, key := range []string{"activity.reading", "activity.films", "activity.games"} {
			if _, err := tx.Exec(`UPDATE activities SET counts = ? WHERE match_key = ?`, T(key+".counts"), matchKey(T(key))); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE tags SET whole_days = 0 WHERE match_key = ?`, matchKey(T("tag.restaurant"))); err != nil {
			return err
		}
	case 3:
		// Easy to tell apart side by side, for color-blind eyes too: green, violet, blue, orange.
		for key, color := range map[string]int{"tag.vegetarian": 0, "tag.vegan": 6, "tag.healthy": 4, "tag.restaurant": 2} {
			if _, err := tx.Exec(`UPDATE tags SET color = ? WHERE match_key = ?`, color, matchKey(T(key))); err != nil {
				return err
			}
		}
	case 4:
		if err := addCounted(tx, "activity.social", "times"); err != nil {
			return err
		}
		return addCounted(tx, "activity.sick", "days")
	}
	return nil
}

// addCounted adds an activity that is counted rather than timed, with its usual kinds. An owner who
// already has one of that name keeps it as it is, and only gets the missing kinds.
func addCounted(tx *sql.Tx, key, measure string) error {
	var id int64
	err := tx.QueryRow(`SELECT id FROM activities WHERE match_key = ?`, matchKey(T(key))).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		a, err := createActivity(tx, T(key))
		if err != nil {
			return err
		}
		id = a.ID
		if err := updateActivity(tx, id, activityPatch{Measure: &measure}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	for kind := range strings.SplitSeq(T(key+".subjects"), ", ") {
		if _, err := keepSubject(tx, id, kind); err != nil {
			return err
		}
	}
	return nil
}

// openBackupSource opens an existing database read-only, without migrating it: a backup made with
// a newer image must not migrate the database under the running server.
func openBackupSource(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf(T("cli.backupNoDB"), path)
	}
	return sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(10000)")
}

func withTx(db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after Commit
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func each(q querier, fn func(*sql.Rows) error, query string, args ...any) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// collect never returns a nil slice, which JSON would turn into null.
func collect[R any](q querier, scan func(*sql.Rows) (R, error), query string, args ...any) ([]R, error) {
	out := []R{}
	err := each(q, func(r *sql.Rows) error {
		v, err := scan(r)
		out = append(out, v)
		return err
	}, query, args...)
	return out, err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	return err
}

// changed turns "no row matched" into errNotFound.
func changed(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return errNotFound
}

// ---------------------------------------------------------------------------
// Settings

func setting(q querier, key string) (string, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func setSetting(q querier, key, value string) error {
	_, err := q.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func deleteSettings(q querier, keys ...string) error {
	for _, k := range keys {
		if _, err := q.Exec(`DELETE FROM settings WHERE key = ?`, k); err != nil {
			return err
		}
	}
	return nil
}
