package security

import (
	"mcp-mysql-server/errors"
	"strings"
)

// DangerousKeywords are SQL keywords that should be rejected.
var DangerousKeywords = []string{
	"DROP", "ALTER", "TRUNCATE", "GRANT", "REVOKE",
	"CREATE", "FLUSH", "KILL", "LOCK", "UNLOCK",
	"SHOW PROCESSLIST", "SHUTDOWN", "SUPER",
}

// ValidateQuery checks if a query is safe to execute.
func ValidateQuery(query string, allowInsert, allowUpdate, allowDelete bool) error {
	query = strings.TrimSpace(query)
	if query == "" {
		return errors.ErrInvalidQuery
	}

	queryUpper := strings.ToUpper(query)

	// Check for multiple statements
	if strings.Contains(query, ";") && !strings.HasSuffix(strings.TrimRight(query, " \t\n"), ";") {
		// Multiple semicolons or semicolon not at the end
		if countSemicolons(query) > 1 {
			return errors.ErrMultipleStatements
		}
	}

	// Check for dangerous keywords
	for _, keyword := range DangerousKeywords {
		if strings.Contains(queryUpper, keyword) {
			return errors.ErrDangerousKeyword
		}
	}

	// Check query type
	if strings.HasPrefix(queryUpper, "SELECT") {
		return nil
	}
	if strings.HasPrefix(queryUpper, "INSERT") {
		if !allowInsert {
			return errors.ErrQueryNotAllowed
		}
		return nil
	}
	if strings.HasPrefix(queryUpper, "UPDATE") {
		if !allowUpdate {
			return errors.ErrQueryNotAllowed
		}
		return nil
	}
	if strings.HasPrefix(queryUpper, "DELETE") {
		if !allowDelete {
			return errors.ErrQueryNotAllowed
		}
		return nil
	}

	return errors.ErrQueryNotAllowed
}

// countSemicolons counts semicolons in the query, ignoring those in strings.
func countSemicolons(query string) int {
	count := 0
	inString := false
	escapeNext := false

	for _, char := range query {
		if escapeNext {
			escapeNext = false
			continue
		}
		if char == '\\' {
			escapeNext = true
			continue
		}
		if char == '\'' || char == '"' {
			inString = !inString
			continue
		}
		if !inString && char == ';' {
			count++
		}
	}

	return count
}

