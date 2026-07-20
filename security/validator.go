package security

import (
	"mcp-mysql-server/errors"
	"strings"
)

// Statement groups gated by the three permission toggles. A statement's group
// is determined by its leading keyword.
var (
	// readWriteStatements are permitted when AllowReadWrite is set.
	readWriteStatements = []string{"SELECT", "WITH", "INSERT", "UPDATE", "DELETE"}
	// ddlStatements are permitted when AllowDDL is set.
	ddlStatements = []string{"ALTER", "DROP", "TRUNCATE"}
)

// ValidateQuery checks whether a query is safe to execute. It enforces, in order:
// non-empty input, a single statement only, and that the statement type is
// permitted by the permission toggles.
//
//   - allowAll   → any single statement is permitted (dangerous; overrides the rest).
//   - allowRW    → SELECT / WITH / INSERT / UPDATE / DELETE.
//   - allowDDL   → ALTER / DROP / TRUNCATE.
//
// Anything else (GRANT, REVOKE, CREATE, FLUSH, KILL, SHUTDOWN, SHOW, …) is only
// reachable via allowAll.
func ValidateQuery(query string, allowRW, allowDDL, allowAll bool) error {
	query = strings.TrimSpace(query)
	if query == "" {
		return errors.ErrInvalidQuery
	}

	// Reject multiple statements. A single optional trailing semicolon is fine;
	// any semicolon that separates statements is not.
	if countSemicolons(strings.TrimRight(query, "; \t\n")) > 0 {
		return errors.ErrMultipleStatements
	}

	// Dangerous mode: allow any single statement regardless of type.
	if allowAll {
		return nil
	}

	queryUpper := strings.ToUpper(query)
	if hasLeadingKeyword(queryUpper, readWriteStatements) {
		if !allowRW {
			return errors.ErrQueryNotAllowed
		}
		return nil
	}
	if hasLeadingKeyword(queryUpper, ddlStatements) {
		if !allowDDL {
			return errors.ErrQueryNotAllowed
		}
		return nil
	}

	return errors.ErrQueryNotAllowed
}

// hasLeadingKeyword reports whether the (already upper-cased) query begins with
// any of the given keywords on a word boundary, so "UPDATES" or "DROPLET" are
// not mistaken for "UPDATE"/"DROP".
func hasLeadingKeyword(queryUpper string, keywords []string) bool {
	for _, kw := range keywords {
		if !strings.HasPrefix(queryUpper, kw) {
			continue
		}
		if len(queryUpper) == len(kw) {
			return true
		}
		// Next char after the keyword must be a non-identifier byte.
		c := queryUpper[len(kw)]
		if c != '_' && !isAlphaNum(c) {
			return true
		}
	}
	return false
}

func isAlphaNum(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// countSemicolons counts semicolons in the query, ignoring those inside string
// literals (single- or double-quoted) and escaped characters.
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
