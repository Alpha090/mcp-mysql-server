// Package keychain stores and retrieves secrets in the macOS login keychain via
// the built-in `security` CLI. It is used to keep credential-set passwords off
// disk: only credential names and usernames are persisted to JSON, while the
// passwords live in the keychain under a fixed service name.
//
// This implementation is macOS-specific (it shells out to /usr/bin/security).
package keychain

import (
	"fmt"
	"os/exec"
	"strings"
)

// Service is the keychain service name under which all credential passwords are
// stored. Each credential set's name is used as the account.
const Service = "mcp-mysql-server"

// Set stores (or updates) the password for the given account. The -U flag makes
// `add-generic-password` overwrite an existing item instead of failing.
func Set(account, password string) error {
	cmd := exec.Command("security", "add-generic-password",
		"-a", account,
		"-s", Service,
		"-w", password,
		"-U",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain set failed for %q: %v: %s", account, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Get returns the password stored for the given account.
func Get(account string) (string, error) {
	cmd := exec.Command("security", "find-generic-password",
		"-a", account,
		"-s", Service,
		"-w",
	)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("keychain get failed for %q: %v", account, err)
	}
	// `security -w` prints the password followed by a trailing newline.
	return strings.TrimRight(string(out), "\r\n"), nil
}

// Delete removes the stored password for the given account. It is not an error
// if no such item exists.
func Delete(account string) error {
	cmd := exec.Command("security", "delete-generic-password",
		"-a", account,
		"-s", Service,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		// A missing item is fine — deletion is idempotent.
		if strings.Contains(msg, "could not be found") {
			return nil
		}
		return fmt.Errorf("keychain delete failed for %q: %v: %s", account, err, msg)
	}
	return nil
}
