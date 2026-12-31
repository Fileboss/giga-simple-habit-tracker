-- counts: what the subjects of the activity are, in the plural ("books"), when their number means
-- something. Empty for sport or music, which are measured in time.
ALTER TABLE activities ADD COLUMN counts TEXT NOT NULL DEFAULT '';

-- whole_days: count the days when every meal carries the tag (vegetarian), or else the days with at
-- least one such meal (restaurant).
ALTER TABLE tags ADD COLUMN whole_days INTEGER NOT NULL DEFAULT 1;
