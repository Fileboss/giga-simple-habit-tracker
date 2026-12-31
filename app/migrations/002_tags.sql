-- meaning: what the agent reads to decide whether a tag applies to a meal.
CREATE TABLE tags (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  name      TEXT NOT NULL,
  match_key TEXT NOT NULL UNIQUE,
  meaning   TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE TABLE entry_tags (
  entry_id INTEGER NOT NULL REFERENCES entries (id) ON DELETE CASCADE,
  tag_id   INTEGER NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
  PRIMARY KEY (entry_id, tag_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX entry_tags_by_tag ON entry_tags (tag_id);
