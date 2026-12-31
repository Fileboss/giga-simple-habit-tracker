-- A third kind of entry, the night. SQLite cannot change a CHECK: entries is rebuilt. The order
-- matters: foreign keys are on and cannot be turned off inside a transaction, so dropping entries
-- while entry_tags still points at it would delete every tag of every meal.
CREATE TABLE entries_new (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  kind        TEXT NOT NULL CHECK (kind IN ('session', 'meal', 'night')),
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
  bedtime     TEXT NOT NULL DEFAULT '',
  wake_time   TEXT NOT NULL DEFAULT '',
  quality     TEXT NOT NULL DEFAULT '' CHECK (quality IN ('', 'good', 'average', 'bad')),
  source      TEXT NOT NULL CHECK (source IN ('web', 'agent')),
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  deleted_at  INTEGER,
  CHECK (kind <> 'session' OR (activity_id IS NOT NULL AND slot IS NULL AND calories IS NULL)),
  CHECK (kind <> 'meal' OR (slot IS NOT NULL AND menu <> '' AND activity_id IS NULL AND subject_id IS NULL AND minutes IS NULL)),
  -- A night belongs to the day of waking up. Each of its three facts may be missing, not all.
  CHECK (CASE kind WHEN 'night' THEN bedtime || wake_time || quality <> '' AND activity_id IS NULL AND subject_id IS NULL AND minutes IS NULL
      AND slot IS NULL AND menu = '' AND calories IS NULL AND time = '' ELSE bedtime || wake_time || quality = '' END)
) STRICT;

INSERT INTO entries_new (id, kind, day, time, note, activity_id, subject_id, minutes, slot, menu, calories, breakdown, source, created_at, updated_at, deleted_at)
  SELECT id, kind, day, time, note, activity_id, subject_id, minutes, slot, menu, calories, breakdown, source, created_at, updated_at, deleted_at FROM entries;

-- Numbers already given to purged entries are not given again.
DELETE FROM sqlite_sequence WHERE name = 'entries_new';
INSERT INTO sqlite_sequence (name, seq) SELECT 'entries_new', seq FROM sqlite_sequence WHERE name = 'entries';

CREATE TABLE entry_tags_new (
  entry_id INTEGER NOT NULL REFERENCES entries_new (id) ON DELETE CASCADE,
  tag_id   INTEGER NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
  PRIMARY KEY (entry_id, tag_id)
) STRICT, WITHOUT ROWID;
INSERT INTO entry_tags_new SELECT entry_id, tag_id FROM entry_tags;

DROP TABLE entry_tags;
DROP TABLE entries;
ALTER TABLE entries_new RENAME TO entries;
ALTER TABLE entry_tags_new RENAME TO entry_tags;

CREATE INDEX entries_by_day ON entries (day);
CREATE INDEX entries_by_subject ON entries (subject_id);
CREATE INDEX entry_tags_by_tag ON entry_tags (tag_id);

-- measure: what sums up the activity, its hours (sport), how many times (going out) or how many days
-- (being ill: two symptoms on one day are one day).
ALTER TABLE activities ADD COLUMN measure TEXT NOT NULL DEFAULT 'time' CHECK (measure IN ('time', 'times', 'days'));
-- kept: chosen by the owner or given at the start; it stays even when nothing uses it yet.
ALTER TABLE subjects ADD COLUMN kept INTEGER NOT NULL DEFAULT 0;
