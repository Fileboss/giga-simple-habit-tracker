# Scope of v1

What has been decided. Words with a capital are defined in the [glossary](../GLOSSARY.md); the
reasons behind the structuring choices are in [adr](adr).

## Journal

- The Agent is the main way in; the web app is for looking, then for correcting.
- An Entry is a Session, a Meal or a Night ([ADR 3](adr/0003-two-entry-shapes-no-custom-measures.md),
  [ADR 4](adr/0004-a-night-belongs-to-the-day-of-waking-up.md)). All take an optional note, the first
  two an optional time.
- A Session has an Activity, an optional Subject and an optional duration. Without a duration it counts in the
  frequency, not in the time spent.
- A Meal has a Slot, a Menu, and optional Estimated calories with their Breakdown. No protein,
  carbohydrate or fat. The Agent has to give both; they are optional by hand.
- A Meal can carry Tags: vegetarian, vegan, healthy and restaurant to start with. The Owner can add,
  rename and delete them, choose their color, and write what each one means.
- A Night has a bedtime, a wake time and a Quality, each optional but not all missing. It belongs to
  the Day of waking up; a second one on the same Day is refused.
- Sport, music, reading, films, video games, social life and sick days exist from the start. The Owner can add, rename and archive Activities,
  and merge two Subjects.
- An Activity is measured in time, in number of times as social life is, or in number of days as
  illness is. The usual kinds of Outing and illness are proposed from the start; the Owner can add Subjects ahead of any Session.
- Typing a Subject searches the ones already used in the Activity, by words in any order, without case
  or accents, and shows the time spent on each.
- Any past Day is accepted, never a future one.
- A deleted Entry can be restored for 30 days.

## Statistics

- By week, month or year, current or past. One view for everything, one per Activity, one for Meals.
- One page per Subject, since the start: total time, Sessions, first and last Day.
- Per Activity: Sessions and time against the Usual pace, days since the last Session, trend, split by
  Subject.
- The Usual pace leaves out the periods the journal does not cover; without any, nothing is compared.
- Meals: Estimated calories per Day, and the average over Counted days, saying how many there are. The
  current week shows the last seven Days instead, too short as it is.
- Share of the Meals that carry each Tag.
- Sleep: average length, bedtime and wake time, and number of good, average and bad Nights.
- Review of a year, next to the year before at the same date, in parts: how many Days for each
  Tag; how the Owner slept; how many books, films and games, for how long, and which ones; the time given to each other
  Activity. Nothing is added up across Activities, which would mean nothing.
- An Activity says whether its Subjects are counted, and as what (books); a Tag whether it counts Whole
  days or Days with at least one Meal.
- The Agent has more figures than the page: longest runs, habits by weekday, most frequent Menus.
- Year calendar with one square per Day. Under every view, a month calendar: choosing a Day shows its
  Entries, which can be corrected there. There is no separate list of Entries.

## MCP

- The Agent can log, correct, delete and restore an Entry, and read Entries and statistics.
- When it corrects a Menu, it has to work out the Estimated calories again.
- It can create an Activity or a Tag, once the Owner has agreed. It cannot archive, delete or merge
  them.
- It deduces the Tags of a Meal from their meaning, without asking, among the existing ones only. This
  is the exception to the rule that it logs only what it is told.
- It can search the Subjects with their totals, to reuse a title or to say how long was spent on it.
- Something done with other people is logged twice: as an Outing, and as the film or the Meal it also
  was. Only the latter gets a duration. It asks when it cannot tell whether the Owner was alone.
- An illness is logged day by day, only for the Days it is told about: it is never assumed to go on.
- For a film watched to the end, it may use the running time when it is sure of it, and says so.
- It works out Estimated calories before calling the tool
  ([ADR 1](adr/0001-the-agent-estimates-calories.md)). It never invents a time or a duration.
- The app tells it today's Day. Each time it logs something, it gets back what that Day already
  holds, so that it can spot a duplicate. Nothing is blocked.

## Application

- One Go binary, one SQLite file, one Docker image. No outgoing connection.
- One person per instance ([ADR 2](adr/0002-one-person-per-instance.md)): one password for the web
  app, one revocable token for MCP.
- Installable on a phone's home screen. Needs a connection to the server.
- French or English, chosen by a setting.
- JSON export.

## Not in v1

Sleep measured by a device, naps. Goals, streaks to keep up, reminders: the Review only recalls the longest run of the past. Food database, photos of meals. Custom measures such as distance or pages.
Reading lists or finished books. Several people. Offline use. Import.
