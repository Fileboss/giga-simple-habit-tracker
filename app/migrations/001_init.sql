-- Key/value: password_hash, mcp_token_hash, mcp_token_created_at.
CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
) STRICT;

CREATE TABLE sessions (
  token_hash   BLOB PRIMARY KEY,
  csrf_token   TEXT NOT NULL,
  created_at   INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL
) STRICT;

CREATE TABLE login_attempts (
  key             TEXT PRIMARY KEY,
  failures        INTEGER NOT NULL,
  last_failure_at INTEGER NOT NULL,
  locked_until    INTEGER NOT NULL
) STRICT;

-- match_key: the name in lower case without accents, so that "Vélo" and "velo" are the same.
CREATE TABLE activities (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  name      TEXT NOT NULL,
  match_key TEXT NOT NULL UNIQUE,
  color     INTEGER NOT NULL,
  archived  INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE subjects (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  activity_id INTEGER NOT NULL REFERENCES activities (id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  match_key   TEXT NOT NULL,
  UNIQUE (activity_id, match_key)
) STRICT;

-- day: YYYY-MM-DD, the journal day (it ends at 4 a.m.). time: HH:MM, only when it is known.
CREATE TABLE entries (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  kind        TEXT NOT NULL CHECK (kind IN ('session', 'meal')),
  day         TEXT NOT NULL,
  time        TEXT NOT NULL DEFAULT '',
  note        TEXT NOT NULL DEFAULT '',
  activity_id INTEGER REFERENCES activities (id),
  subject_id  INTEGER REFERENCES subjects (id),
  minutes     INTEGER CHECK (minutes > 0),
  slot        TEXT CHECK (slot IN ('breakfast', 'lunch', 'dinner', 'snack')),
  menu        TEXT NOT NULL DEFAULT '',
  calories    INTEGER CHECK (calories >= 0),
  breakdown   TEXT NOT NULL DEFAULT '',
  source      TEXT NOT NULL CHECK (source IN ('web', 'agent')),
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  deleted_at  INTEGER,
  CHECK (kind <> 'session' OR (activity_id IS NOT NULL AND slot IS NULL AND calories IS NULL)),
  CHECK (kind <> 'meal' OR (slot IS NOT NULL AND menu <> '' AND activity_id IS NULL AND subject_id IS NULL AND minutes IS NULL))
) STRICT;

CREATE INDEX entries_by_day ON entries (day);
CREATE INDEX entries_by_subject ON entries (subject_id);
