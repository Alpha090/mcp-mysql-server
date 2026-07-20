# MCP MySQL Server over SSH

A Model Context Protocol (MCP) server implementation in Go that enables LLM agents to securely query MySQL databases through SSH tunnels.

## Features

- **Secure SSH Tunneling**: Establishes encrypted SSH tunnels to remote MySQL servers
- **Generic SQL Execution**: Runs statements gated by three permission toggles
- **Tiered Permissions**: Independent `read/write`, `schema-change`, and `allow-all` toggles
- **Named Credential Sets**: Per-connection credentials with passwords kept in the macOS keychain
- **Connectivity Testing**: `test_connection` verifies the tunnel + DB without running a query
- **Query Logging**: Optional logging of all queries for auditing
- **MCP Protocol**: Full implementation of Model Context Protocol over stdio (JSON-RPC 2.0)

## Prerequisites

- Go 1.21 or later
- Access to SSH server (bastion or MySQL host)
- SSH private key or SSH agent
- MySQL database credentials

## Installation

1. Clone or navigate to the project directory:
```bash
cd local/scripts/mcp-mysql-server
```

2. Install dependencies:
```bash
go mod download
```

3. Build the server:
```bash
go build -o mcp-mysql-server
```

## Configuration

Create a `.env` file or set environment variables:

```bash
# SSH Configuration
SSH_HOST=bastion.example.com
SSH_PORT=22
SSH_USER=deploy
SSH_KEY_PATH=/path/to/private_key
# OR use SSH_AUTH_SOCK for SSH agent (automatically detected)

# MySQL Configuration (seeds the "default" credential set)
DB_HOST=mysql.internal
DB_PORT=3306
DB_USER=readonly_user
DB_PASSWORD=secret
DB_NAME=test

# Permission toggles (three independent on/off groups)
ALLOW_READ_WRITE=true   # SELECT, INSERT, UPDATE, DELETE
ALLOW_DDL=false         # ALTER, DROP, TRUNCATE
ALLOW_ALL=false         # any statement incl. GRANT/CREATE/etc. — overrides the others (DANGEROUS)
LOG_QUERIES=true

# Query Limits
MAX_QUERY_TIME=30s
MAX_ROWS=1000
```

See `.env.example` for a complete example.

## Usage

### Running the Server

The server communicates via stdio (stdin/stdout) as per MCP protocol:

```bash
./mcp-mysql-server
```

### Integration with MCP Clients

Configure your MCP client (e.g., Cursor, Claude Desktop) to use this server:

**For Cursor** - Add to `~/.cursor/mcp.json`:
```json
{
  "mcpServers": {
    "mysql": {
      "command": "/path/to/mcp-mysql-server/bin/mysql-mcp-server",
      "env": {
        "SSH_HOST": "bastion.example.com",
        "SSH_PORT": "22",
        "SSH_USER": "deploy",
        "SSH_KEY_PATH": "~/.ssh/id_rsa",
        "DB_HOST": "mysql.internal",
        "DB_PORT": "3306",
        "DB_USER": "readonly_user",
        "DB_PASSWORD": "your_mysql_password_here",
        "DB_NAME": "test",
        "ALLOW_READ_WRITE": "true",
        "ALLOW_DDL": "false",
        "ALLOW_ALL": "false",
        "LOG_QUERIES": "true",
        "MAX_QUERY_TIME": "30s",
        "MAX_ROWS": "1000"
      }
    }
  }
}
```

**For Claude Desktop** - Add to `~/Library/Application Support/Claude/claude_desktop_config.json` (macOS) or similar location:
```json
{
  "mcpServers": {
    "mysql": {
      "command": "/path/to/mcp-mysql-server/bin/mysql-mcp-server",
      "env": {
        "SSH_HOST": "bastion.example.com",
        "SSH_PORT": "22",
        "SSH_USER": "deploy",
        "SSH_KEY_PATH": "~/.ssh/id_rsa",
        "DB_HOST": "mysql.internal",
        "DB_PORT": "3306",
        "DB_USER": "readonly_user",
        "DB_PASSWORD": "your_mysql_password_here",
        "DB_NAME": "test",
        "ALLOW_READ_WRITE": "true",
        "ALLOW_DDL": "false",
        "ALLOW_ALL": "false",
        "LOG_QUERIES": "true",
        "MAX_QUERY_TIME": "30s",
        "MAX_ROWS": "1000"
      }
    }
  }
}
```

**Note**: 
- Replace `your_mysql_password_here` with your actual MySQL password
- Make sure the `command` path points to your compiled binary (or use `go run` if running from source)
- After adding the configuration, restart Cursor/Claude Desktop

## Install as a Claude Code Plugin

This repo doubles as a single-plugin Claude Code marketplace, so you can install
the MySQL MCP server on any machine without hand-editing MCP config.

**Add the marketplace and install:**
```
/plugin marketplace add Alpha090/mcp-mysql-server
/plugin install mysql-mcp@sql-mcp
```

When you enable the plugin, Claude Code prompts you (via `.claude-plugin/plugin.json`
`userConfig`) for:

- **SSH tunnel:** host, user, and private-key path (defaults to `~/.ssh/id_rsa`; a
  leading `~` is expanded for you).
- **MySQL:** user, password (stored in your OS keychain), and default database.
  These seed the `default` credential set used by connections that don't name one.
- **Permission toggles:** three independent switches (change anytime with
  `/plugin configure mysql-mcp@sql-mcp`):
  - `Allow read/write` — `SELECT`, `INSERT`, `UPDATE`, `DELETE` (default: on).
  - `Allow schema changes` — `ALTER`, `DROP`, `TRUNCATE` (default: off).
  - `Allow all queries (DANGEROUS)` — any statement incl. `GRANT`/`CREATE`/etc.;
    overrides the other two (default: off).

The plugin launches the bundled binary at `${CLAUDE_PLUGIN_ROOT}/bin/mysql-mcp-server`.

**Multiple connections:** target hosts are read from
`~/.config/mysql-mcp/connections.json` (override with `CONNECTIONS_FILE`). Add them
at runtime with the `add_connection` tool — the file and its directory are created
automatically — or copy `connections.example.json` there to seed it. A missing file
is fine: the server starts with no named connections. Pick a target per query with
the `connection` argument to `run_query`; no separate switch step is needed.

**Local development / testing** (without publishing):
```
claude --plugin-dir ./                       # load this dir as a plugin for one session
# or register the local marketplace:
claude plugin marketplace add ./
claude plugin install mysql-mcp@sql-mcp
```

**Rebuilding the bundled binary** (after changing Go source):
```
go build -o bin/mysql-mcp-server .
```

> Note: `bin/mysql-mcp-server` is a macOS arm64 build. On another OS/arch, rebuild
> with the appropriate `GOOS`/`GOARCH` before installing.

## Available Tools

### `run_query`

Execute a SQL query on a MySQL connection.

**Parameters:**
- `query` (string, required): The SQL query to execute
- `connection` (string, optional): Name of the connection to run against. If omitted,
  the last-used connection is reused — or the only connection, if just one is configured.
  There is no separate "switch" step; pass `connection` whenever you want to change target.

**Supported Query Types** (gated by the permission toggles):
- `SELECT` / `WITH`: Returns query results as JSON array of objects (requires `ALLOW_READ_WRITE`)
- `INSERT` / `UPDATE` / `DELETE`: Returns number of affected rows (requires `ALLOW_READ_WRITE`)
- `ALTER` / `DROP` / `TRUNCATE`: requires `ALLOW_DDL`
- anything else (`GRANT`, `CREATE`, …): requires `ALLOW_ALL` (dangerous)

**Example:**
```json
{
  "name": "run_query",
  "arguments": {
    "query": "SELECT id, name FROM users WHERE status = 'active' LIMIT 10",
    "connection": "primary"
  }
}
```

### `test_connection`

Verify connectivity for a connection **without running a query**. Establishes the SSH
tunnel and DB connection, performs a `SELECT VERSION()` round-trip, and reports the
outcome. Useful after `add_connection`/`update_connection`, or to diagnose a failed
query — the error distinguishes an SSH-tunnel failure (`ssh connection failed`) from a
database failure (`database connection failed`).

**Parameters:**
- `connection` (string, optional): Name of the connection to test. If omitted, the
  last-used connection is used — or the only connection, if just one is configured.

**Example success result:**
```json
{"ok":true,"connection":"primary","host":"10.0.0.10","ssh_host":"bastion.example.com","database":"test","server_version":"8.0.36"}
```

### Connection management

- `list_connections` — list configured connections (name, host, description, credential, active).
- `add_connection` — add a named connection (`name`, `host`, optional `description`, optional
  `credential`); persisted to the connections file, whose parent directory is created automatically.
- `update_connection` — change a connection's `host`, `description`, and/or `credential`.
- `remove_connection` — delete a named connection.

All connections share the same SSH tunnel settings; the MySQL **host** and the
**credential set** vary per connection.

### Credential management

Credential sets are named username + password pairs that connections attach to. The
`default` set is seeded from `DB_USER`/`DB_PASSWORD`; connections with no `credential`
use it. Passwords for runtime-created sets are stored in the **macOS keychain** (service
`mcp-mysql-server`) — only names and usernames are written to
`~/.config/mysql-mcp/credentials.json`.

- `add_credential` — create a set (`name`, `user`, `password`); password goes to the keychain.
- `list_credentials` — list sets with usernames (never passwords); marks the `default` set.
- `remove_credential` — delete a set and its keychain password (`default` cannot be removed).

Attach a credential when creating or updating a connection, e.g.
`update_connection { "name": "primary", "credential": "reporting" }`.

## Security Features

1. **Statement classification**: Each query is classified by its leading keyword and gated by three permission toggles (`ALLOW_READ_WRITE`, `ALLOW_DDL`, `ALLOW_ALL`)
2. **Blocked by default**: `ALTER`/`DROP`/`TRUNCATE` need `ALLOW_DDL`; `GRANT`/`CREATE`/etc. need `ALLOW_ALL`
3. **Multiple Statement Prevention**: Detects and rejects queries with multiple statements
4. **Keychain-backed credentials**: Credential-set passwords live in the macOS keychain, not on disk
5. **Query Logging**: Optional logging of all queries for auditing
6. **Least Privilege**: Use database users with minimal required permissions

## Security Recommendations

- Use a database user with limited privileges (only SELECT/INSERT/UPDATE/DELETE on needed tables)
- Do not use a database superuser account
- Enable `LOG_QUERIES=true` for production auditing
- Keep `ALLOW_DDL` and `ALLOW_ALL` off unless you need schema/admin statements
- Use SSH key authentication instead of passwords
- Consider using SSH agent for key management
- Implement proper host key verification in production (currently uses `InsecureIgnoreHostKey`)

## Error Handling

The server follows Go best practices:
- Static error variables for all returned errors
- Comprehensive error logging before returning errors
- Proper error context in log messages

## Testing

### Unit Tests

Run unit tests:
```bash
go test ./...
```

### Manual Testing

1. Start the server
2. Connect an MCP client
3. Execute sample queries:
   - `SELECT * FROM users LIMIT 5`
   - `INSERT INTO logs (message) VALUES ('test')`
   - `UPDATE users SET status = 'active' WHERE id = 1`
   - `DELETE FROM temp_data WHERE created_at < NOW() - INTERVAL 1 DAY`

## Architecture

```
┌─────────────┐
│  MCP Client │
│  (Cursor)   │
└──────┬──────┘
       │ JSON-RPC 2.0 (stdio)
       │
┌──────▼──────────────────┐
│   MCP Server            │
│   (main.go)             │
└──────┬──────────────────┘
       │
       ├──► SSH Tunnel Manager
       │    └──► SSH Connection
       │
       ├──► Database Connection
       │    └──► MySQL (via SSH)
       │
       └──► Query Tool
            └──► Security Validator
```

## Project Structure

```
mcp-mysql-server/
├── main.go              # Entry point
├── go.mod               # Go module
├── README.md            # This file
├── .env.example         # Example configuration
├── config/             # Configuration management
├── mcp/                 # MCP protocol implementation
├── tunnel/              # SSH tunnel management
├── db/                  # Database connection
├── tools/               # MCP tools (query execution)
├── security/            # Query validation
├── logger/              # Logging utilities
└── errors/              # Static error definitions
```

## Limitations

- Currently supports MySQL only
- No connection pooling (single connection)
- No query result pagination (limited by MAX_ROWS)
- Host key verification disabled (use in trusted networks only)

## Future Enhancements

- Support for PostgreSQL and other databases
- Connection pooling
- Query result pagination
- Query caching
- Metrics and monitoring
- Proper SSH host key verification
- Support for UPDATE statements (already supported)

## License

This is a standalone project with no dependencies on the parent codebase.

