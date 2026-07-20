package security

import (
	"mcp-mysql-server/errors"
	"testing"
)

// ValidateQuery signature: (query, allowRW, allowDDL, allowAll).

func TestValidateQuery_Select_RequiresReadWrite(t *testing.T) {
	if err := ValidateQuery("SELECT * FROM users", true, false, false); err != nil {
		t.Errorf("Expected SELECT to be valid with allowRW, got: %v", err)
	}
	if err := ValidateQuery("SELECT * FROM users", false, false, false); err != errors.ErrQueryNotAllowed {
		t.Errorf("Expected SELECT to be rejected without allowRW, got: %v", err)
	}
}

func TestValidateQuery_WithCTE_IsReadWrite(t *testing.T) {
	if err := ValidateQuery("WITH t AS (SELECT 1) SELECT * FROM t", true, false, false); err != nil {
		t.Errorf("Expected WITH query to be valid with allowRW, got: %v", err)
	}
}

func TestValidateQuery_ReadWriteGroup(t *testing.T) {
	stmts := []string{
		"INSERT INTO users (name) VALUES ('t')",
		"UPDATE users SET name = 't' WHERE id = 1",
		"DELETE FROM users WHERE id = 1",
	}
	for _, q := range stmts {
		if err := ValidateQuery(q, true, false, false); err != nil {
			t.Errorf("Expected %q to be valid with allowRW, got: %v", q, err)
		}
		if err := ValidateQuery(q, false, false, false); err != errors.ErrQueryNotAllowed {
			t.Errorf("Expected %q to be rejected without allowRW, got: %v", q, err)
		}
	}
}

func TestValidateQuery_DDLGroup(t *testing.T) {
	stmts := []string{
		"DROP TABLE users",
		"ALTER TABLE users ADD COLUMN age INT",
		"TRUNCATE TABLE users",
	}
	for _, q := range stmts {
		// Blocked when only read/write is on.
		if err := ValidateQuery(q, true, false, false); err != errors.ErrQueryNotAllowed {
			t.Errorf("Expected %q to be rejected without allowDDL, got: %v", q, err)
		}
		// Allowed when DDL is on.
		if err := ValidateQuery(q, false, true, false); err != nil {
			t.Errorf("Expected %q to be valid with allowDDL, got: %v", q, err)
		}
	}
}

func TestValidateQuery_OtherStatements_OnlyUnderAllowAll(t *testing.T) {
	stmts := []string{
		"GRANT ALL ON db.* TO 'u'@'%'",
		"CREATE TABLE t (id INT)",
		"SHOW PROCESSLIST",
	}
	for _, q := range stmts {
		if err := ValidateQuery(q, true, true, false); err != errors.ErrQueryNotAllowed {
			t.Errorf("Expected %q to be rejected without allowAll, got: %v", q, err)
		}
		if err := ValidateQuery(q, false, false, true); err != nil {
			t.Errorf("Expected %q to be valid with allowAll, got: %v", q, err)
		}
	}
}

func TestValidateQuery_AllowAll_OverridesGroups(t *testing.T) {
	if err := ValidateQuery("DROP TABLE users", false, false, true); err != nil {
		t.Errorf("Expected allowAll to permit DROP, got: %v", err)
	}
}

func TestValidateQuery_LeadingKeywordBoundary(t *testing.T) {
	// "UPDATES" must not be treated as an UPDATE statement; it falls through to
	// the "other" group and is rejected unless allowAll.
	if err := ValidateQuery("UPDATES SET x = 1", true, false, false); err != errors.ErrQueryNotAllowed {
		t.Errorf("Expected 'UPDATES' not to match UPDATE, got: %v", err)
	}
}

func TestValidateQuery_MultipleStatements(t *testing.T) {
	if err := ValidateQuery("SELECT * FROM users; DELETE FROM logs", true, true, true); err != errors.ErrMultipleStatements {
		t.Errorf("Expected multiple statements to be rejected, got: %v", err)
	}
}

func TestValidateQuery_EmptyQuery(t *testing.T) {
	if err := ValidateQuery("", true, true, true); err != errors.ErrInvalidQuery {
		t.Errorf("Expected empty query to be rejected, got: %v", err)
	}
}
