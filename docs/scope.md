# Scope of v1

What has been decided. Words with a capital are defined in the [glossary](../GLOSSARY.md); the
reasons behind the structuring choices are in [adr](adr).

## Journal

- The Agent is the main way in; the web app is for looking, then for correcting.
- An Entry is a Session or a Meal ([ADR 3](adr/0003-two-entry-shapes-no-custom-measures.md)). Both
  take an optional time and note.
- A Session has an Activity, an optional Subject and an optional duration. Without a duration it counts in the
  frequency, not in the time spent.
- A Meal has a Slot, a Menu, and optional Estimated calories with their Breakdown. No protein,
  carbohydrate or fat. The Agent has to give both; they are optional by hand.
- A Meal can carry Tags: vegetarian, vegan, healthy and restaurant to start with. The Owner can add,
  rename and delete them, choose their color, and write what each one means.
- Sport, music, reading, films and video games exist from the start. The Owner can add, rename and archive Activities,
  and merge two Subjects.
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
- Review of a year, next to the year before at the same date, in three parts: how many Days for each
  Tag; how many books, films and games, for how long, and which ones; the time given to each other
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

Goals, streaks to keep up, reminders: the Review only recalls the longest run of the past. Food database, photos of meals. Custom measures such as distance or pages.
Reading lists or finished books. Several people. Offline use. Import.
