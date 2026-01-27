package security

import (
	"mcp-mysql-server/errors"
	"testing"
)

func TestValidateQuery_Select(t *testing.T) {
	err := ValidateQuery("SELECT * FROM users", true, true, true)
	if err != nil {
		t.Errorf("Expected SELECT query to be valid, got error: %v", err)
	}
}

func TestValidateQuery_Insert_Allowed(t *testing.T) {
	err := ValidateQuery("INSERT INTO users (name) VALUES ('test')", true, true, true)
	if err != nil {
		t.Errorf("Expected INSERT query to be valid when allowed, got error: %v", err)
	}
}

func TestValidateQuery_Insert_NotAllowed(t *testing.T) {
	err := ValidateQuery("INSERT INTO users (name) VALUES ('test')", false, true, true)
	if err != errors.ErrQueryNotAllowed {
		t.Errorf("Expected INSERT query to be rejected when not allowed, got: %v", err)
	}
}

func TestValidateQuery_Update_Allowed(t *testing.T) {
	err := ValidateQuery("UPDATE users SET name = 'test' WHERE id = 1", true, true, true)
	if err != nil {
		t.Errorf("Expected UPDATE query to be valid when allowed, got error: %v", err)
	}
}

func TestValidateQuery_Update_NotAllowed(t *testing.T) {
	err := ValidateQuery("UPDATE users SET name = 'test' WHERE id = 1", true, false, true)
	if err != errors.ErrQueryNotAllowed {
		t.Errorf("Expected UPDATE query to be rejected when not allowed, got: %v", err)
	}
}

func TestValidateQuery_Delete_Allowed(t *testing.T) {
	err := ValidateQuery("DELETE FROM users WHERE id = 1", true, true, true)
	if err != nil {
		t.Errorf("Expected DELETE query to be valid when allowed, got error: %v", err)
	}
}

func TestValidateQuery_Delete_NotAllowed(t *testing.T) {
	err := ValidateQuery("DELETE FROM users WHERE id = 1", true, true, false)
	if err != errors.ErrQueryNotAllowed {
		t.Errorf("Expected DELETE query to be rejected when not allowed, got: %v", err)
	}
}

func TestValidateQuery_DangerousKeyword(t *testing.T) {
	err := ValidateQuery("DROP TABLE users", true, true, true)
	if err != errors.ErrDangerousKeyword {
		t.Errorf("Expected DROP query to be rejected, got: %v", err)
	}
}

func TestValidateQuery_MultipleStatements(t *testing.T) {
	err := ValidateQuery("SELECT * FROM users; DELETE FROM logs", true, true, true)
	if err != errors.ErrMultipleStatements {
		t.Errorf("Expected multiple statements to be rejected, got: %v", err)
	}
}

func TestValidateQuery_EmptyQuery(t *testing.T) {
	err := ValidateQuery("", true, true, true)
	if err != errors.ErrInvalidQuery {
		t.Errorf("Expected empty query to be rejected, got: %v", err)
	}
}

