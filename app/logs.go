package main

import (
	"log/slog"
	"sync"
	"time"
)

// A refusal or an error repeated at every request (a full database, a blocked address that keeps
// trying) must not fill the disk: each message is written at most once a minute.
const logEvery = time.Minute

var logged = struct {
	sync.Mutex
	last map[string]time.Time
}{last: map[string]time.Time{}}

func logOnce(level func(string, ...any), msg string, args ...any) {
	logged.Lock()
	defer logged.Unlock()
	t := time.Now()
	if t.Sub(logged.last[msg]) < logEvery {
		return
	}
	if len(logged.last) > 1000 {
		clear(logged.last)
	}
	logged.last[msg] = t
	level(msg, args...)
}

func errorLog(context string, err error) { logOnce(slog.Error, context, "err", err) }
