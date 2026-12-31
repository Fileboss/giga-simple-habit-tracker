# Scope of v1

What has been decided. Words with a capital are defined in the [glossary](../GLOSSARY.md); the
reasons behind the structuring choices are in [adr](adr).

## Journal

- The Agent is the main way in; the web app is for looking, then for correcting.
- An Entry is a Session or a Meal ([ADR 3](adr/0003-two-entry-shapes-no-custom-measures.md)). Both
  take an optional time and note.
- A Session has an Activity, a Subject and an optional duration. Without a duration it counts in the
  frequency, not in the time spent.
- A Meal has a Slot, a Menu, and optional Estimated calories with their Breakdown. No protein,
  carbohydrate or fat.
- Sport, music and reading exist from the start. The Owner can add, rename and archive Activities,
  and merge two Subjects.
- Any past Day is accepted, never a future one.
- A deleted Entry can be restored for 30 days.

## Statistics

- Per Activity: Sessions and time this week against the Usual pace, days since the last Session.
- Year calendar, one square per Day.
- Trend by week or by month, and split by Subject.
- Meals: Estimated calories per Day, and the 7-day average over Counted days, saying how many there are.

## MCP

- The Agent can log, correct, delete and restore an Entry, and read Entries and statistics.
- It can create an Activity, once the Owner has agreed. It cannot archive, delete or merge.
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

Goals, streaks, reminders. Food database, photos of meals. Custom measures such as distance or pages.
Reading lists or finished books. Several people. Offline use. Import.
