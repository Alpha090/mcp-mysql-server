package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// ConnectionEntry defines a named MySQL connection target.
type ConnectionEntry struct {
	Name        string `json:"name"`
	Host        string `json:"host"`
	Description string `json:"description,omitempty"`
}

type connectionsFile struct {
	Connections []ConnectionEntry `json:"connections"`
}

// SaveConnections writes connection entries to a JSON file.
func SaveConnections(path string, entries []ConnectionEntry) error {
	f := connectionsFile{Connections: entries}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling connections: %w", err)
	}
	return os.WriteFile(path, data, 0644)
}

// LoadConnections reads connection entries from a JSON file.
// Returns nil slice (not error) if the file does not exist.
func LoadConnections(path string) ([]ConnectionEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading connections file: %w", err)
	}

	var f connectionsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parsing connections file: %w", err)
	}

	if len(f.Connections) == 0 {
		return nil, fmt.Errorf("connections file has no entries")
	}

	names := make(map[string]bool)
	for _, c := range f.Connections {
		if c.Name == "" || c.Host == "" {
			return nil, fmt.Errorf("connection entry must have both name and host")
		}
		if names[c.Name] {
			return nil, fmt.Errorf("duplicate connection name: %s", c.Name)
		}
		names[c.Name] = true
	}

	return f.Connections, nil
}
