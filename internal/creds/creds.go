package creds

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const version = 1

// Entry is one saved server credential.
type Entry struct {
	Token   string    `json:"token"`
	Scope   string    `json:"scope,omitempty"`
	SavedAt time.Time `json:"saved_at"`
}

// Store is the on-disk credential file.
type Store struct {
	Version    int              `json:"version"`
	LastServer string           `json:"last_server,omitempty"`
	Servers    map[string]Entry `json:"servers,omitempty"`
}

// Path returns the per-user credential file path.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "litebenchy", "credentials.json"), nil
}

// NormalizeServer reduces a server URL to scheme + host, trimming paths and
// trailing slashes so credentials match regardless of how the user typed it.
func NormalizeServer(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return strings.TrimRight(s, "/")
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host, "/")
}

func empty() Store {
	return Store{Version: version, Servers: map[string]Entry{}}
}

// Load reads the per-user store. A missing file is an empty store.
func Load() (Store, error) {
	path, err := Path()
	if err != nil {
		return empty(), err
	}
	return LoadFrom(path)
}

// LoadFrom reads a store from a specific path.
func LoadFrom(path string) (Store, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty(), nil
	}
	if err != nil {
		return empty(), err
	}
	var s Store
	if err := json.Unmarshal(b, &s); err != nil {
		return empty(), err
	}
	if s.Servers == nil {
		s.Servers = map[string]Entry{}
	}
	s.Version = version
	return s, nil
}

// Get returns the saved credential for a server.
func (s Store) Get(server string) (Entry, bool) {
	e, ok := s.Servers[NormalizeServer(server)]
	return e, ok
}

// Save stores a token for a server in the per-user file.
func Save(server, token, scope string) error {
	path, err := Path()
	if err != nil {
		return err
	}
	return SaveTo(path, server, token, scope)
}

// SaveTo stores a token in a specific file.
func SaveTo(path, server, token, scope string) error {
	s, err := LoadFrom(path)
	if err != nil {
		s = empty()
	}
	if s.Servers == nil {
		s.Servers = map[string]Entry{}
	}
	key := NormalizeServer(server)
	if key == "" {
		return errors.New("server URL is required")
	}
	s.Version = version
	s.LastServer = key
	s.Servers[key] = Entry{Token: token, Scope: scope, SavedAt: time.Now().UTC()}
	return write(path, s)
}

// Delete removes a saved credential for a server.
func Delete(server string) error {
	path, err := Path()
	if err != nil {
		return err
	}
	return DeleteFrom(path, server)
}

// DeleteFrom removes a credential from a specific file.
func DeleteFrom(path, server string) error {
	s, err := LoadFrom(path)
	if err != nil {
		return err
	}
	key := NormalizeServer(server)
	delete(s.Servers, key)
	if s.LastServer == key {
		s.LastServer = ""
	}
	if len(s.Servers) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return write(path, s)
}

func write(path string, s Store) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "credentials-*.tmp")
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
		// Windows cannot replace an existing file with Rename.
		_ = os.Remove(path)
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	}
	return nil
}
