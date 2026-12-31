# giga-simple-habit-tracker

A self-hosted journal of what you actually do: meals, sleep, sport, music, books, films, video games,
evenings out. Tell your AI agent, it logs it through [MCP](https://modelcontextprotocol.io); the web app shows the
statistics. One Go binary, one SQLite file, a few MB of RAM.

[Version française](README.fr.md)

> “I had a raclette with 4 potatoes last night, then ran for half an hour.”

The agent works out the calories, guesses the tags (vegetarian, restaurant…), files the run under your
existing “Running”, and tells you if that dinner was already logged.

![The year: days for each tag of the meals, sleep, books, films and games with the time spent on each, then the other activities month by month](docs/screenshots/review.png)

<p align="center">
  <img src="docs/screenshots/activity.png" width="62%" alt="Video games: time by month, and hours spent on each title since the start">
  <img src="docs/screenshots/phone.png" width="30%" alt="Month calendar on a phone: one bar per activity and the calories of each day">
</p>

- **Statistics** by week, month and year, compared with your own usual pace.
- **Time per title**: 18 h on *Age of Empires II*, with search so that nothing is entered twice.
- **Sleep and sick days, as you tell them**: bedtime, wake time, good or bad night. No device needed.
- **Your activities and tags**, and everything can be corrected by hand.
- **Private**: no outgoing connection, JSON export. English or French, light and dark, on your phone too.

No goals, streaks, reminders or accounts: one person per instance ([scope](docs/scope.md)).

## Install

```yaml
# compose.yaml
services:
  habits:
    image: ghcr.io/fileboss/giga-simple-habit-tracker:1
    restart: unless-stopped
    ports: ["127.0.0.1:5260:5260"]
    volumes: ["./data:/data"]
    environment:
      HABITS_ORIGIN: https://journal.example.com   # exact URL you open in the browser
      HABITS_LANG: en                              # or fr
      TZ: Europe/Paris
```

```sh
mkdir -p data && sudo chown 1000:1000 data
docker compose up -d
docker compose logs habits | grep setup   # link to choose the password
```

Then create a token in the settings: the app gives the command that connects Claude Code. Any MCP
client that supports Streamable HTTP and a custom header works.

The [guide](docs/GUIDE.md) covers the rest: hardening, use without HTTPS, configuration, MCP tools,
backup.

## Data model

![Tables activities, subjects, entries and tags, and how they are linked](docs/diagrams/data-model.svg)

An entry is a session (activity, subject, minutes), a meal (slot, menu, calories, tags) or a night
(bedtime, wake time, quality); see [why](docs/adr). Three more tables hold the settings, the
browser sessions and the failed logins. Drawn with
[simple-modelisation](https://github.com/Fileboss/simple-modelisation).

## Development

`cd app && go test ./...`, nothing else to install. Start with the [glossary](GLOSSARY.md) and the
[decisions](docs/adr); security choices are in [SECURITY.md](SECURITY.md).

## License

MIT
