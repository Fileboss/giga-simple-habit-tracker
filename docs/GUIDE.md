# Guide

## A hardened deployment

The image has no shell, runs as user 1000 and needs neither a capability nor a writable file system.

```yaml
services:
  habits:
    image: ghcr.io/fileboss/giga-simple-habit-tracker:1.0.0   # a full version, to choose your updates
    restart: unless-stopped
    user: "1000:1000"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    mem_limit: 128m
    pids_limit: 64
    ports: ["127.0.0.1:5260:5260"]
    volumes: ["./data:/data"]
    environment:
      HABITS_ORIGIN: https://journal.example.com
      TZ: Europe/Paris
```

Put it behind a reverse proxy that serves HTTPS. On a trusted network without HTTPS, set
`HABITS_ORIGIN` to the `http://` address and `HABITS_INSECURE_HTTP` to `true`. The app never opens a
connection itself: its outgoing traffic can be blocked.

## Configuration

| Variable | Default | |
|---|---|---|
| `HABITS_ORIGIN` | required | public URL of the app, without a path |
| `HABITS_LANG` | `en` | `en` or `fr`; set it before the first start, it also names the first activities and tags |
| `TZ` | `UTC` | time zone; a day ends at 4 a.m. |
| `HABITS_TRUSTED_PROXIES` | | addresses of your reverse proxy, comma-separated, so that failed logins are counted per client; `127.0.0.1` always is |
| `HABITS_INSECURE_HTTP` | `false` | allow an `http://` origin |
| `HABITS_ADDR`, `HABITS_DB` | `:5260`, `/data/habits.db` | |

## Agent

The endpoint is `/mcp`, with the header `Authorization: Bearer <token>`. For Claude Code:

```sh
claude mcp add --transport http --scope user journal https://journal.example.com/mcp \
  --header "Authorization: Bearer habits_…"
```

The machine running the agent must be able to reach the app, which can stay on a private network.

| Tool | |
|---|---|
| `get_journal` | today's date, activities and subjects, meaning of the tags, what is already logged today |
| `log_session`, `log_meal`, `log_night` | log what was done; a meal needs its calories, their working and its tags |
| `update_entry`, `delete_entry`, `restore_entry` | correct |
| `list_entries`, `find_subjects` | read entries; search titles, with the time spent on each |
| `get_stats`, `get_year_review` | statistics of a period; a year in figures |
| `create_activity`, `create_tag` | after asking you |

## Backup and update

```sh
docker compose exec habits habits backup /data/copy.db   # consistent copy while running
docker compose exec habits habits password               # forgotten password: prints a new one
```

To restore, stop the container, replace `data/habits.db` with a copy, delete `habits.db-wal` and
`habits.db-shm`, and start again. Migrations run at startup and cannot be undone: back up before an
update.

## Code

The web app is plain JavaScript, embedded in the binary.

| File in `app/` | |
|---|---|
| `stats.go`, `review.go`, `sleep.go`, `day.go` | every rule about statistics, nights and dates, without HTTP |
| `journal.go` | entries, activities, subjects and tags; used by both the web app and MCP |
| `mcp.go` | the agent's tools and instructions |
| `web.go`, `api.go`, `auth.go` | pages, JSON API of the web app, password and sessions |
