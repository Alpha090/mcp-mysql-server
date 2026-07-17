package security

import (
	"mcp-mysql-server/errors"
	"regexp"
	"strings"
)

// DangerousKeywords are SQL keywords/statements that are rejected outright,
// regardless of the ALLOW_* flags, because they can alter schema, permissions,
// or server state.
var DangerousKeywords = []string{
	"DROP", "ALTER", "TRUNCATE", "GRANT", "REVOKE",
	"CREATE", "FLUSH", "KILL", "LOCK", "UNLOCK",
	"SHOW PROCESSLIST", "SHUTDOWN", "SUPER",
}

// dangerousRe matches any dangerous keyword on a word boundary, case-insensitive.
// Word boundaries prevent false positives on identifiers that merely contain a
// keyword (e.g. "created_at", "locked", "grants").
var dangerousRe = buildDangerousRegexp(DangerousKeywords)

func buildDangerousRegexp(keywords []string) *regexp.Regexp {
	parts := make([]string, len(keywords))
	for i, kw := range keywords {
		parts[i] = regexp.QuoteMeta(kw)
	}
	return regexp.MustCompile(`(?i)\b(` + strings.Join(parts, "|") + `)\b`)
}

// ValidateQuery checks whether a query is safe to execute. It enforces, in order:
// non-empty input, a single statement only, no dangerous keywords, and that the
// statement type is permitted by the ALLOW_* flags.
func ValidateQuery(query string, allowInsert, allowUpdate, allowDelete bool) error {
	query = strings.TrimSpace(query)
	if query == "" {
		return errors.ErrInvalidQuery
	}

	// Reject multiple statements. A single optional trailing semicolon is fine;
	// any semicolon that separates statements is not.
	if countSemicolons(strings.TrimRight(query, "; \t\n")) > 0 {
		return errors.ErrMultipleStatements
	}

	// Reject dangerous keywords outright.
	if dangerousRe.MatchString(query) {
		return errors.ErrDangerousKeyword
	}

	// Enforce statement-type permissions.
	queryUpper := strings.ToUpper(query)
	switch {
	case strings.HasPrefix(queryUpper, "SELECT"):
		return nil
	case strings.HasPrefix(queryUpper, "INSERT"):
		if !allowInsert {
			return errors.ErrQueryNotAllowed
		}
		return nil
	case strings.HasPrefix(queryUpper, "UPDATE"):
		if !allowUpdate {
			return errors.ErrQueryNotAllowed
		}
		return nil
	case strings.HasPrefix(queryUpper, "DELETE"):
		if !allowDelete {
			return errors.ErrQueryNotAllowed
		}
		return nil
	default:
		return errors.ErrQueryNotAllowed
	}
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
