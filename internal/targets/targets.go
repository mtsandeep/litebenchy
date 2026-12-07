package targets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const version = 1

// Target is a saved URL benchmark target, including advanced request options.
type Target struct {
	URL           string    `json:"url"`
	Label         string    `json:"label"`
	Method        string    `json:"method,omitempty"`
	Body          string    `json:"body,omitempty"`
	Headers       []string  `json:"headers,omitempty"`
	Cookies       []string  `json:"cookies,omitempty"`
	Basic         string    `json:"basic,omitempty"`
	PreAuthURL    string    `json:"pre_auth_url,omitempty"`
	PreAuthMethod string    `json:"pre_auth_method,omitempty"`
	PreAuthBody   string    `json:"pre_auth_body,omitempty"`
	Hosts         []string  `json:"hosts,omitempty"`
	SavedAt       time.Time `json:"saved_at,omitempty"`
}

// Saved is a named target.
type Saved struct {
	Name   string
	Target Target
}

type store struct {
	Version int               `json:"version"`
	Targets map[string]Target `json:"targets"`
}

// Path returns the per-user saved-target file.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "litebenchy", "targets.json"), nil
}

func empty() store {
	return store{Version: version, Targets: map[string]Target{}}
}

// Load reads the per-user saved targets.
func Load() ([]Saved, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	return LoadFrom(path)
}

// LoadFrom reads saved targets from a specific file.
func LoadFrom(path string) ([]Saved, error) {
	s, err := loadStore(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(s.Targets))
	for name := range s.Targets {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Saved, 0, len(names))
	for _, name := range names {
		out = append(out, Saved{Name: name, Target: s.Targets[name]})
	}
	return out, nil
}

// Save stores a named target in the per-user file.
func Save(name string, t Target) error {
	path, err := Path()
	if err != nil {
		return err
	}
	return SaveTo(path, name, t)
}

// SaveTo stores a named target in a specific file.
func SaveTo(path, name string, t Target) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("target name is required")
	}
	s, err := loadStore(path)
	if err != nil {
		s = empty()
	}
	if s.Targets == nil {
		s.Targets = map[string]Target{}
	}
	s.Version = version
	t.SavedAt = time.Now().UTC()
	s.Targets[name] = t
	return write(path, s)
}

// Delete removes a named target.
func Delete(name string) error {
	path, err := Path()
	if err != nil {
		return err
	}
	return DeleteFrom(path, name)
}

// DeleteFrom removes a named target from a specific file.
func DeleteFrom(path, name string) error {
	s, err := loadStore(path)
	if err != nil {
		return err
	}
	delete(s.Targets, strings.TrimSpace(name))
	if len(s.Targets) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return write(path, s)
}

func loadStore(path string) (store, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty(), nil
	}
	if err != nil {
		return empty(), err
	}
	var s store
	if err := json.Unmarshal(b, &s); err != nil {
		return empty(), err
	}
	if s.Targets == nil {
		s.Targets = map[string]Target{}
	}
	s.Version = version
	return s, nil
}

func write(path string, s store) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "targets-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	}
	return nil
}
