package errors

import "errors"

// Package-level static errors used by the mcp-mysql-server package.
var (
	ErrInvalidQuery         = errors.New("invalid query")
	ErrQueryNotAllowed      = errors.New("query type not allowed")
	ErrMultipleStatements   = errors.New("multiple statements not allowed")
	ErrDangerousKeyword     = errors.New("query contains dangerous keyword")
	ErrSSHConnectionFailed  = errors.New("ssh connection failed")
	ErrDBConnectionFailed   = errors.New("database connection failed")
	ErrQueryExecutionFailed = errors.New("query execution failed")
	ErrConfigInvalid        = errors.New("invalid configuration")
	ErrConnectionNotFound   = errors.New("connection not found")
	ErrNoActiveConnection   = errors.New("no connection selected: pass the 'connection' argument to run_query (see list_connections), or add one with add_connection")
	ErrCredentialNotFound   = errors.New("credential not found")
	ErrCredentialExists     = errors.New("credential already exists")
	ErrCredentialReserved   = errors.New("'default' is a reserved credential name")
)
