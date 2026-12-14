package llm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Store persists pool configuration edited from the console.
//
// config.yaml seeds the pool at first start. Anything saved from the
// Settings page is written here and wins from then on, so a new RunPod URL
// does not mean editing YAML and restarting the harness.
type Store struct {
	path string
}

// NewStore returns a store writing to path. A blank path disables saving
// and every method tolerates a nil store.
func NewStore(path string) *Store {
	if path == "" {
		return nil
	}
	return &Store{path: path}
}

// Path reports where the store writes.
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Load reads the saved configuration. A missing file is not an error:
// it just means nothing has been saved yet.
func (s *Store) Load() (*Config, error) {
	if s == nil {
		return nil, nil
	}

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("could not read %s: %w", s.path, err)
	}
	return &cfg, nil
}

// Save writes the configuration, replacing the file atomically so a crash
// mid-write cannot leave a half-written pool behind.
func (s *Store) Save(cfg Config) error {
	if s == nil {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	// 0600: this file holds API keys.
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
