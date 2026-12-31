package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// ---------------------------------------------------------------------------
// The password: Argon2id with the parameters of the OWASP Password Storage Cheat Sheet
// (m = 19 MiB, t = 2, p = 1), stored in PHC format.

const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16

	minPassword = 15 // characters
	maxPassword = 1024
)

const (
	settingPassword  = "password_hash"
	settingToken     = "mcp_token_hash"
	settingTokenDate = "mcp_token_created_at"
)

// At most two computations at once, 19 MiB each.
var argonSem = make(chan struct{}, 2)

var releaseTimer struct {
	sync.Mutex
	t *time.Timer
}

func argonKey(pw, salt []byte, t, m uint32, p uint8, n uint32) []byte {
	argonSem <- struct{}{}
	key := argon2.IDKey(pw, salt, t, m, p, n)
	<-argonSem
	// Give the memory back to the system once logins calm down; Go would keep it for minutes.
	releaseTimer.Lock()
	defer releaseTimer.Unlock()
	if releaseTimer.t != nil {
		releaseTimer.t.Stop()
	}
	releaseTimer.t = time.AfterFunc(2*time.Second, debug.FreeOSMemory)
	return key
}

func hashPassword(pw string) string {
	salt := make([]byte, argonSaltLen)
	rand.Read(salt)
	key := argonKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

func verifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 256*1024 || t > 10 || p == 0 {
		return false
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(argonKey([]byte(pw), salt, t, m, p, uint32(len(want))), want) == 1
}

// setPassword replaces the password and closes every session.
func setPassword(tx *sql.Tx, pw string) error {
	if n := utf8.RuneCountInString(pw); n < minPassword {
		return invalid("err.passwordShort", minPassword)
	}
	if len(pw) > maxPassword {
		return invalid("err.tooLong", maxPassword)
	}
	if err := setSetting(tx, settingPassword, hashPassword(pw)); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM sessions`)
	return err
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// ---------------------------------------------------------------------------
// The MCP token: 256 random bits, only its hash is kept. One at a time.

const tokenPrefix = "habits_"

func newMCPToken(tx *sql.Tx) (string, error) {
	token := tokenPrefix + randomToken()
	if err := setSetting(tx, settingToken, hex.EncodeToString(tokenHash(token))); err != nil {
		return "", err
	}
	return token, setSetting(tx, settingTokenDate, today().String())
}

func validMCPToken(q querier, token string) (bool, error) {
	want, err := setting(q, settingToken)
	if err != nil || want == "" {
		return false, err
	}
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(tokenHash(token))), []byte(want)) == 1, nil
}

// ---------------------------------------------------------------------------
// Failed logins, kept in the database so that a restart does not reset them:
//   - per address: a block, longer each time;
//   - overall: a slowdown, one minute at most. A block would let anyone lock the owner out.

type limitRule struct {
	threshold int64 // failures allowed before anything happens
	base, max time.Duration
}

func (r limitRule) delay(failures int64) time.Duration {
	if failures < r.threshold {
		return 0
	}
	if shift := failures - r.threshold; shift < 20 {
		return min(r.base<<shift, r.max)
	}
	return r.max
}

var (
	ipRule      = limitRule{threshold: 10, base: 30 * time.Second, max: time.Hour}
	overallRule = limitRule{threshold: 20, base: time.Second, max: time.Minute}
)

const (
	overallKey     = "all"
	attemptsWindow = 24 * time.Hour // without a failure for this long, a counter starts again at zero
)

// ipKey: an IPv6 device owns a whole /64 and could change address at every try.
func ipKey(ip string) string {
	if p := net.ParseIP(ip); p != nil && p.To4() == nil {
		return "ip:" + p.Mask(net.CIDRMask(64, 128)).String()
	}
	return "ip:" + ip
}

func recentFailures(q querier, key string) (failures, lockedUntil int64, err error) {
	var last int64
	err = q.QueryRow(`SELECT failures, last_failure_at, locked_until FROM login_attempts WHERE key = ?`, key).Scan(&failures, &last, &lockedUntil)
	if errors.Is(err, sql.ErrNoRows) || err == nil && nowMs()-last > attemptsWindow.Milliseconds() {
		return 0, 0, nil
	}
	return failures, lockedUntil, err
}

func recordFailure(tx *sql.Tx, key string, r limitRule) error {
	n, _, err := recentFailures(tx, key)
	if err != nil {
		return err
	}
	t := nowMs()
	_, err = tx.Exec(`INSERT INTO login_attempts (key, failures, last_failure_at, locked_until) VALUES (?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET failures = excluded.failures, last_failure_at = excluded.last_failure_at, locked_until = excluded.locked_until`,
		key, n+1, t, t+r.delay(n+1).Milliseconds())
	return err
}

// ---------------------------------------------------------------------------
// Sessions: a random token in the cookie, only its hash in the database. They last 90 days
// without use, 180 days at most.

const (
	sessionIdle  = 90 * 24 * time.Hour
	sessionMax   = 180 * 24 * time.Hour
	sessionTouch = time.Hour // last_seen_at is written at most once an hour
)

type session struct {
	Hash              []byte
	CSRF              string
	Created, LastSeen int64
}

func (s *session) expiry() int64 {
	return min(s.LastSeen+sessionIdle.Milliseconds(), s.Created+sessionMax.Milliseconds())
}

func createSession(q querier) (string, *session, error) {
	token, t := randomToken(), nowMs()
	s := &session{Hash: tokenHash(token), CSRF: randomToken(), Created: t, LastSeen: t}
	_, err := q.Exec(`INSERT INTO sessions (token_hash, csrf_token, created_at, last_seen_at) VALUES (?, ?, ?, ?)`, s.Hash, s.CSRF, t, t)
	return token, s, err
}

// lookupSession returns the valid session of the token, or errNotFound. touched says its end moved.
func lookupSession(q querier, token string) (s *session, touched bool, err error) {
	if token == "" || len(token) > 100 {
		return nil, false, errNotFound
	}
	s = &session{Hash: tokenHash(token)}
	err = q.QueryRow(`SELECT csrf_token, created_at, last_seen_at FROM sessions WHERE token_hash = ?`, s.Hash).Scan(&s.CSRF, &s.Created, &s.LastSeen)
	if err != nil {
		return nil, false, notFound(err)
	}
	t := nowMs()
	if t >= s.expiry() {
		return nil, false, errNotFound // housekeeping removes it
	}
	if t-s.LastSeen >= sessionTouch.Milliseconds() {
		s.LastSeen, touched = t, true
		_, err = q.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, t, s.Hash)
	}
	return s, touched, err
}
