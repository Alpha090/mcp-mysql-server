package tools

import (
	"context"
	"database/sql"
	"mcp-mysql-server/config"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/security"
	"strings"
)

// QueryTool handles SQL query execution.
type QueryTool struct {
	db  *sql.DB
	cfg *config.Config
	log *logger.Logger
}

// NewQueryTool creates a new query tool.
func NewQueryTool(db *sql.DB, cfg *config.Config, log *logger.Logger) *QueryTool {
	return &QueryTool{
		db:  db,
		cfg: cfg,
		log: log,
	}
}

// RunQuery executes a SQL query and returns results.
func (q *QueryTool) RunQuery(ctx context.Context, query string) (interface{}, error) {
	if q.cfg.Sec.LogQueries {
		q.log.Info("Executing query: %s", query)
	}

	// Validate query
	if err := security.ValidateQuery(query, q.cfg.Sec.AllowInsert, q.cfg.Sec.AllowUpdate, q.cfg.Sec.AllowDelete); err != nil {
		q.log.Error("Query validation failed: %v", err)
		return nil, err
	}

	// Create context with timeout
	queryCtx, cancel := context.WithTimeout(ctx, q.cfg.Sec.MaxQueryTime)
	defer cancel()

	queryUpper := strings.ToUpper(strings.TrimSpace(query))

	// Execute query based on type
	if strings.HasPrefix(queryUpper, "SELECT") {
		return q.executeSelect(queryCtx, query)
	}

	// For INSERT, UPDATE, DELETE
	return q.executeMutation(queryCtx, query)
}

// executeSelect executes a SELECT query.
func (q *QueryTool) executeSelect(ctx context.Context, query string) (interface{}, error) {
	rows, err := q.db.QueryContext(ctx, query)
	if err != nil {
		q.log.Error("Query execution failed: %v", err)
		return nil, errors.ErrQueryExecutionFailed
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		q.log.Error("Failed to get columns: %v", err)
		return nil, errors.ErrQueryExecutionFailed
	}

	var results []map[string]interface{}
	rowCount := 0

	for rows.Next() {
		if rowCount >= q.cfg.Sec.MaxRows {
			q.log.Warn("Query result truncated at %d rows", q.cfg.Sec.MaxRows)
			break
		}

		values := make([]interface{}, len(columns))
		valuePtrs := make([]interface{}, len(columns))
		for i := range values {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			q.log.Error("Failed to scan row: %v", err)
			return nil, errors.ErrQueryExecutionFailed
		}

		row := make(map[string]interface{})
		for i, col := range columns {
			val := values[i]
			if b, ok := val.([]byte); ok {
				val = string(b)
			}
			row[col] = val
		}

		results = append(results, row)
		rowCount++
	}

	if err := rows.Err(); err != nil {
		q.log.Error("Row iteration error: %v", err)
		return nil, errors.ErrQueryExecutionFailed
	}

	return results, nil
}

// executeMutation executes INSERT, UPDATE, or DELETE queries.
func (q *QueryTool) executeMutation(ctx context.Context, query string) (interface{}, error) {
	result, err := q.db.ExecContext(ctx, query)
	if err != nil {
		q.log.Error("Mutation execution failed: %v", err)
		return nil, errors.ErrQueryExecutionFailed
	}

	affectedRows, err := result.RowsAffected()
	if err != nil {
		q.log.Error("Failed to get affected rows: %v", err)
		return nil, errors.ErrQueryExecutionFailed
	}

	return map[string]interface{}{
		"affected_rows": affectedRows,
	}, nil
}
