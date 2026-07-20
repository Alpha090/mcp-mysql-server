// Package credentials manages named MySQL credential sets (username + password)
// that connections can attach to. The special "default" set is seeded from the
// plugin config (DB_USER/DB_PASSWORD) and is used by any connection that does
// not name a credential.
//
// Only credential names and usernames are persisted to disk (credentials.json);
// passwords for runtime-created sets are stored in the macOS keychain via the
// keychain package. The "default" set's password is never persisted here — it
// comes from the environment on each start.
package credentials

import (
	"encoding/json"
	"fmt"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/keychain"
	"os"
	"path/filepath"
	"sync"
)

// DefaultName is the reserved name of the credential seeded from plugin config.
const DefaultName = "default"

// CredentialInfo describes a credential set for listing (never includes a password).
type CredentialInfo struct {
	Name      string `json:"name"`
	User      string `json:"user"`
	IsDefault bool   `json:"is_default"`
}

// entry is the on-disk representation of a named credential (no password).
type entry struct {
	Name string `json:"name"`
	User string `json:"user"`
}

type credentialsFile struct {
	Credentials []entry `json:"credentials"`
}

// Store resolves connection credentials, seeding a "default" set from config and
// keeping any additional named sets in a JSON metadata file plus the keychain.
type Store struct {
	mu              sync.Mutex
	path            string
	defaultUser     string
	defaultPassword string
	named           map[string]string // name -> user
}

// NewStore builds a credential store. defaultUser/defaultPassword seed the
// "default" set; path is the credentials metadata file (created on first write).
func NewStore(defaultUser, defaultPassword, path string) (*Store, error) {
	named, err := loadFile(path)
	if err != nil {
		return nil, err
	}
	return &Store{
		path:            path,
		defaultUser:     defaultUser,
		defaultPassword: defaultPassword,
		named:           named,
	}, nil
}

// Resolve returns the username and password for the given credential name. An
// empty name or "default" resolves to the config-seeded default set.
func (s *Store) Resolve(name string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name == "" || name == DefaultName {
		return s.defaultUser, s.defaultPassword, nil
	}

	user, ok := s.named[name]
	if !ok {
		return "", "", errors.ErrCredentialNotFound
	}
	password, err := keychain.Get(name)
	if err != nil {
		return "", "", err
	}
	return user, password, nil
}

// Has reports whether a credential name is usable (the default or a known set).
func (s *Store) Has(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" || name == DefaultName {
		return true
	}
	_, ok := s.named[name]
	return ok
}

// Add creates a new named credential set: password to the keychain, name+user to
// the metadata file.
func (s *Store) Add(name, user, password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name == "" {
		return fmt.Errorf("credential name is required")
	}
	if name == DefaultName {
		return errors.ErrCredentialReserved
	}
	if user == "" {
		return fmt.Errorf("credential username is required")
	}
	if _, exists := s.named[name]; exists {
		return errors.ErrCredentialExists
	}

	if err := keychain.Set(name, password); err != nil {
		return err
	}
	s.named[name] = user
	if err := saveFile(s.path, s.named); err != nil {
		// Roll back the keychain entry so disk and keychain stay consistent.
		_ = keychain.Delete(name)
		delete(s.named, name)
		return err
	}
	return nil
}

// Remove deletes a named credential set. The "default" set cannot be removed.
func (s *Store) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name == "" || name == DefaultName {
		return errors.ErrCredentialReserved
	}
	if _, exists := s.named[name]; !exists {
		return errors.ErrCredentialNotFound
	}

	if err := keychain.Delete(name); err != nil {
		return err
	}
	delete(s.named, name)
	return saveFile(s.path, s.named)
}

// List returns the default set plus all named sets, without passwords.
func (s *Store) List() []CredentialInfo {
	s.mu.Lock()
	defer s.mu.Unlock()

	infos := make([]CredentialInfo, 0, len(s.named)+1)
	infos = append(infos, CredentialInfo{Name: DefaultName, User: s.defaultUser, IsDefault: true})
	for name, user := range s.named {
		infos = append(infos, CredentialInfo{Name: name, User: user})
	}
	return infos
}

// loadFile reads the credential metadata file into a name->user map. A missing
// file yields an empty map (not an error).
func loadFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("reading credentials file: %w", err)
	}

	var f credentialsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parsing credentials file: %w", err)
	}

	named := make(map[string]string, len(f.Credentials))
	for _, c := range f.Credentials {
		if c.Name == "" || c.User == "" {
			return nil, fmt.Errorf("credential entry must have both name and user")
		}
		if c.Name == DefaultName {
			return nil, fmt.Errorf("credentials file must not define the reserved name %q", DefaultName)
		}
		if _, dup := named[c.Name]; dup {
			return nil, fmt.Errorf("duplicate credential name: %s", c.Name)
		}
		named[c.Name] = c.User
	}
	return named, nil
}

// saveFile writes the name->user map to disk (no passwords). Mirrors the
// connections file layout: 0755 dir, 0644 file.
func saveFile(path string, named map[string]string) error {
	entries := make([]entry, 0, len(named))
	for name, user := range named {
		entries = append(entries, entry{Name: name, User: user})
	}
	data, err := json.MarshalIndent(credentialsFile{Credentials: entries}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling credentials: %w", err)
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("creating credentials dir %s: %w", dir, err)
		}
	}
	return os.WriteFile(path, data, 0644)
}
