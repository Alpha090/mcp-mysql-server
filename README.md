# MCP MySQL Server over SSH

A Model Context Protocol (MCP) server implementation in Go that enables LLM agents to securely query MySQL databases through SSH tunnels.

## Features

- **Secure SSH Tunneling**: Establishes encrypted SSH tunnels to remote MySQL servers
- **Generic SQL Execution**: Supports SELECT, INSERT, UPDATE, and DELETE queries
- **Security Validation**: Query whitelisting, keyword blacklisting, and multiple statement prevention
- **Configurable Permissions**: Control which query types are allowed via environment variables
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

# MySQL Configuration
DB_HOST=mysql.internal
DB_PORT=3306
DB_USER=readonly_user
DB_PASSWORD=secret
DB_NAME=production_db

# Security Flags
ALLOW_INSERT=true
ALLOW_UPDATE=true
ALLOW_DELETE=false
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
      "command": "/Users/abhisheksetty/go-tech/local/scripts/mcp-mysql-server/mcp-mysql-server",
      "env": {
        "SSH_HOST": "13.127.36.129",
        "SSH_PORT": "22",
        "SSH_USER": "te.abhisheksetty",
        "SSH_KEY_PATH": "/Users/abhisheksetty/.ssh/id_rsa",
        "DB_HOST": "10.15.60.135",
        "DB_PORT": "3306",
        "DB_USER": "kb",
        "DB_PASSWORD": "your_mysql_password_here",
        "DB_NAME": "yp",
        "ALLOW_INSERT": "true",
        "ALLOW_UPDATE": "true",
        "ALLOW_DELETE": "false",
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
      "command": "/Users/abhisheksetty/go-tech/local/scripts/mcp-mysql-server/mcp-mysql-server",
      "env": {
        "SSH_HOST": "13.127.36.129",
        "SSH_PORT": "22",
        "SSH_USER": "te.abhisheksetty",
        "SSH_KEY_PATH": "/Users/abhisheksetty/.ssh/id_rsa",
        "DB_HOST": "10.15.60.135",
        "DB_PORT": "3306",
        "DB_USER": "kb",
        "DB_PASSWORD": "your_mysql_password_here",
        "DB_NAME": "yp",
        "ALLOW_INSERT": "true",
        "ALLOW_UPDATE": "true",
        "ALLOW_DELETE": "false",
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

## Available Tools

### `run_query`

Execute a SQL query on the MySQL database.

**Parameters:**
- `query` (string, required): The SQL query to execute

**Supported Query Types:**
- `SELECT`: Returns query results as JSON array of objects
- `INSERT`: Returns number of affected rows
- `UPDATE`: Returns number of affected rows
- `DELETE`: Returns number of affected rows

**Example:**
```json
{
  "name": "run_query",
  "arguments": {
    "query": "SELECT id, name FROM users WHERE status = 'active' LIMIT 10"
  }
}
```

## Security Features

1. **Query Whitelisting**: Only allows SELECT, INSERT, UPDATE, and DELETE queries
2. **Keyword Blacklist**: Rejects queries containing dangerous keywords (DROP, ALTER, TRUNCATE, etc.)
3. **Multiple Statement Prevention**: Detects and rejects queries with multiple statements
4. **Configurable Permissions**: Control which query types are allowed via environment variables
5. **Query Logging**: Optional logging of all queries for auditing
6. **Least Privilege**: Use database users with minimal required permissions

## Security Recommendations

- Use a database user with limited privileges (only SELECT/INSERT/UPDATE/DELETE on needed tables)
- Do not use a database superuser account
- Enable `LOG_QUERIES=true` for production auditing
- Restrict dangerous operations via `ALLOW_DELETE=false` when appropriate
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

