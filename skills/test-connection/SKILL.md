---
name: test-connection
description: Diagnose MySQL-over-SSH connectivity for this plugin using the test_connection tool. Use when a query failed with "database connection failed" or "ssh connection failed", when the user asks "does <connection> connect?" / "can you reach <db>?", after adding or updating a connection, or before running queries against a connection you have not used yet this session.
---

# Testing MySQL-over-SSH connectivity

This plugin reaches MySQL **through an SSH tunnel**: `your machine → SSH_HOST (bastion) → MySQL host:3306`. The per-connection `host` (from `list_connections`) is the **MySQL host as seen from the bastion** — it is *not* dialed directly from the local machine. So local `ping`/`nc` to that host is misleading; use `test_connection` instead, which exercises the real path.

## When to use `test_connection`

Reach for it when:

- A `run_query` call failed with `database connection failed` or `ssh connection failed` and you need to know which stage broke.
- The user asks whether a connection works: "does primary connect?", "can you reach the analytics db?", "is the tunnel up?".
- You just ran `add_connection` or `update_connection` and want to confirm it before querying.
- You are about to query a connection you have not touched yet this session (fail fast with a clear diagnostic instead of a confusing query error).

Do **not** use it as a keepalive/poll loop — it opens a real SSH tunnel + DB round-trip each time it must reconnect. One check is enough.

## How to use it

Call the `test_connection` tool. The `connection` argument is optional:

- **Omit it** to test the last-used connection, or the sole connection if only one is configured.
- **Pass a name** (e.g. `primary`) to test a specific connection. Get valid names from `list_connections`.

It establishes the tunnel + DB connection if needed, does a `SELECT VERSION()` round-trip, and reports the result. It never runs user SQL, so it is always safe regardless of the permission toggles (`ALLOW_READ_WRITE` / `ALLOW_DDL` / `ALLOW_ALL`), and it authenticates with whatever credential set the connection is attached to (`default` if none).

## Interpreting the result

**Success** — a JSON object:

```json
{"ok":true,"connection":"primary","host":"10.0.0.10","ssh_host":"bastion.example.com","database":"test","server_version":"8.0.36"}
```

The connection is fully working end-to-end; `run_query` against it will connect.

**Failure** — an error whose text tells you the stage:

| Error text | Stage that failed | Likely cause & next step |
|---|---|---|
| `ssh connection failed` | Couldn't reach/authenticate to the **bastion** (`ssh_host`) | Wrong `SSH_HOST`/`SSH_USER`, key not in `authorized_keys`, key missing/passphrase-protected, or bastion unreachable (VPN down). Verify manually: `ssh <SSH_USER>@<SSH_HOST>`. |
| `database connection failed` | Tunnel is up, but the **DB** didn't answer | Bastion can't reach the MySQL host/port, wrong `host` for the connection, wrong credentials for the attached set (or wrong `DB_NAME`), or DB not listening on 3306. |
| `credential not found` | The connection references a credential set that doesn't exist | Run `list_credentials`; create it with `add_credential` or re-point the connection with `update_connection`. |
| `connection not found` | Name isn't configured | Run `list_connections`; add it with `add_connection`. |
| `no connection selected: ...` | No name given and none active | Pass `connection`, or add one first. |

## Configuration reminder

The tunnel settings and the `default` credential come from plugin config (`/plugin configure mysql-mcp@sql-mcp`), which sets `SSH_HOST`, `SSH_USER`, `SSH_KEY_PATH`, `DB_USER`, `DB_PASSWORD`, `DB_NAME`. If these are missing the server won't start at all — that's a config problem, not something `test_connection` can diagnose. Per-connection hosts and credential attachments live in `~/.config/mysql-mcp/connections.json`; additional credential sets are stored in `~/.config/mysql-mcp/credentials.json` (usernames only) plus the macOS keychain (passwords), managed with `add_credential` / `list_credentials` / `remove_credential`.
