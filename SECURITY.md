# Security

To report a vulnerability, use *Security → Report a vulnerability* on GitHub rather than a public issue.

## Choices

- **One password**, at least 15 characters, stored with Argon2id. The first one is chosen through a
  one-time link written in the logs, so an instance that has just started cannot be claimed by a
  stranger.
- **Failed logins**: an address is blocked after 10 failures, for longer each time (IPv6 by /64).
  Beyond 20 failures overall, logins are slowed down, by one minute at most: a block would let anyone
  lock the owner out.
- **Sessions**: random 256-bit tokens, only their hash is stored; 90 days without use, 180 at most.
  Changing the password closes all of them.
- **Cross-site requests**: `Origin` and `Sec-Fetch-Site` checks, a token per session, `SameSite=Lax`.
- **Injected content**: menus and notes are always escaped, and the content security policy forbids
  inline scripts and styles.
- **MCP**: one 256-bit bearer token, only its hash is stored, replaced or revoked in the settings. It
  gives read and write access to the whole journal, but not to the password, the token, or the
  removal of an activity. A deletion made by an agent can be undone for 30 days.
- **Container**: static binary without a shell, unprivileged user, works with a read-only file system
  and no capability. No outgoing connection is ever made.
- **Supply chain**: base images and GitHub actions pinned by digest, `govulncheck` every night.

## What it does not protect against

- Someone who can read the data folder or a backup: the database is not encrypted.
- Your AI provider: whatever the agent reads or writes goes through it.
- A plain `http://` address (`HABITS_INSECURE_HTTP`): anyone on the network can read everything.
