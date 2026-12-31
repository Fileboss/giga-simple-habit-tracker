# giga-simple-habit-tracker

A self-hosted journal of what you actually do: meals, sport, music, books, films, video games. You tell your AI agent,
it logs it through [MCP](https://modelcontextprotocol.io), and the web app shows the statistics.
One Go binary, one SQLite file, a ~19 MB image, a few MB of RAM.

[Version française](README.fr.md)

![This week: sessions and time per activity compared with the usual pace, average calories, then the calendar of the month with the entries of the chosen day](docs/screenshots/overview.png)

> “I had a raclette with 4 potatoes last night, then ran for half an hour.”

The agent works out the calories food by food, files the run under your existing “Running” subject,
and tells you if that dinner was already logged.

| | |
|---|---|
| ![Video games: time by month, and hours spent on each title since the start](docs/screenshots/activity.png) | <img src="docs/screenshots/phone.png" width="300" alt="Month calendar on a phone: one bar per activity and the calories of each day"> |

![The year: days for each tag of the meals, then books, films and games with the time spent on each, then the other activities month by month](docs/screenshots/review.png)

## Features

- **Two kinds of entries**: sessions (activity, subject, duration) and meals (menu, calories
  estimated by the agent, with its working).
- **Tags on meals**: vegetarian, vegan, healthy, restaurant, or yours. The agent deduces them from the
  meaning you give to each.
- **Statistics by week, month and year**: compared with your own usual pace at the same stage of the
  previous periods, trend, year and month calendars.
- **Time per title**: 6 h 30 on *The Lord of the Rings*, 18 h on *Age of Empires II*. Existing titles are
  proposed as you type, and the agent looks them up, so that a title is not entered twice.
- **A year in review**: how many days were vegetarian, how many books, films and games and for how
  long, time given to each activity, next to the year before.
- **Your activities**: sport, music, reading, films and video games to start with; add, rename, archive, merge subjects.
- **Everything can be corrected by hand**, and a deleted entry restored for 30 days.
- **Your data stays yours**: no outgoing connection, JSON export.
- Installable on a phone, light and dark, English or French, amd64, arm64 and arm/v7.

No goals, streaks, reminders, food database or multiple accounts: see the [scope](docs/scope.md).

## Install

> No version has been published yet. Until then, run it from the sources: `mkdir -p data && docker compose up --build`.

```yaml
# compose.yaml
services:
  habits:
    image: ghcr.io/fileboss/giga-simple-habit-tracker:1
    restart: unless-stopped
    user: "1000:1000"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    mem_limit: 128m
    ports:
      - "127.0.0.1:5260:5260"
    volumes:
      - ./data:/data
    environment:
      HABITS_ORIGIN: https://journal.example.com   # exact URL you open in the browser
      HABITS_LANG: en                              # or fr
      TZ: Europe/Paris                             # a day ends at 4 a.m. in this time zone
```

```sh
mkdir -p data && sudo chown 1000:1000 data
docker compose up -d
docker compose logs habits | grep setup   # link to choose the password
```

Put it behind a reverse proxy that serves HTTPS. On a trusted network without HTTPS, set
`HABITS_ORIGIN` to the `http://` address and `HABITS_INSECURE_HTTP` to `true`.

## Connect your agent

In the app, open the settings and create a token. For Claude Code, the app gives the full command:

```sh
claude mcp add --transport http --scope user journal https://journal.example.com/mcp \
  --header "Authorization: Bearer habits_…"
```

Any MCP client that supports Streamable HTTP and a custom header works. The machine running the agent
must be able to reach the app; the app can stay on a private network.

| Tool | |
|---|---|
| `get_journal` | today's date, activities and subjects, what is already logged today |
| `log_session`, `log_meal` | log what was done; a meal needs its calories, their working and its tags |
| `update_entry`, `delete_entry`, `restore_entry` | correct |
| `list_entries`, `get_stats` | read |
| `get_year_review` | the year in figures |
| `find_subjects` | search titles, with the time spent on each |
| `create_activity`, `create_tag` | after asking you |

## Configuration

| Variable | Default | |
|---|---|---|
| `HABITS_ORIGIN` | required | public URL of the app, without a path |
| `HABITS_LANG` | `en` | `en` or `fr` |
| `TZ` | `UTC` | time zone |
| `HABITS_TRUSTED_PROXIES` | | addresses of your reverse proxy, comma-separated, so that failed logins are counted per client; `127.0.0.1` always is |
| `HABITS_INSECURE_HTTP` | `false` | allow an `http://` origin |
| `HABITS_ADDR`, `HABITS_DB` | `:5260`, `/data/habits.db` | |

Set `HABITS_LANG` before the first start: it also names the first activities.

## Maintenance

```sh
docker compose exec habits habits backup /data/copy.db   # consistent copy while running
docker compose exec habits habits password               # forgotten password: prints a new one
```

To restore, stop the container, replace `data/habits.db` with a copy, delete `habits.db-wal` and
`habits.db-shm`, and start again. Migrations run at startup; back up before an update.

## Development

Go 1.27, no other tool: `cd app && go test ./...`. The web app is plain JavaScript, embedded in the
binary. Read the [glossary](GLOSSARY.md) first, then the [scope](docs/scope.md) and the
[decisions](docs/adr). Security choices are in [SECURITY.md](SECURITY.md).

| File | |
|---|---|
| `app/stats.go`, `app/day.go` | every rule about statistics and dates, without SQL or HTTP |
| `app/journal.go` | entries, activities and subjects; used by both the web app and MCP |
| `app/mcp.go` | the agent's tools and instructions |
| `app/web.go`, `app/api.go`, `app/auth.go` | pages, JSON API of the web app, password and sessions |

## License

MIT
