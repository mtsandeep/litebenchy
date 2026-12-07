package creds

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNormalizeServer(t *testing.T) {
	cases := map[string]string{
		"https://bench.example.com/":  "https://bench.example.com",
		"bench.example.com":           "https://bench.example.com",
		"http://127.0.0.1:5080/path":  "http://127.0.0.1:5080",
		"  https://a.example.com/// ": "https://a.example.com",
	}
	for in, want := range cases {
		if got := NormalizeServer(in); got != want {
			t.Fatalf("NormalizeServer(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSaveLoadDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "litebenchy", "credentials.json")
	if err := SaveTo(path, "https://one.example.com", "tok-1", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := SaveTo(path, "https://two.example.com/", "tok-2", "manage"); err != nil {
		t.Fatal(err)
	}

	s, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.LastServer != "https://two.example.com" {
		t.Fatalf("last server = %q", s.LastServer)
	}
	if e, ok := s.Get("https://one.example.com"); !ok || e.Token != "tok-1" || e.Scope != "admin" {
		t.Fatalf("one = %+v ok=%v", e, ok)
	}
	if e, ok := s.Get("two.example.com"); !ok || e.Token != "tok-2" {
		t.Fatalf("two = %+v ok=%v", e, ok)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o, want 600", info.Mode().Perm())
		}
	}

	if err := DeleteFrom(path, "https://two.example.com"); err != nil {
		t.Fatal(err)
	}
	s, err = LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.LastServer != "" {
		t.Fatalf("last server after delete = %q", s.LastServer)
	}
	if _, ok := s.Get("https://two.example.com"); ok {
		t.Fatal("two still present")
	}
	if _, ok := s.Get("https://one.example.com"); !ok {
		t.Fatal("one should remain")
	}

	if err := DeleteFrom(path, "https://one.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file should be removed, stat err = %v", err)
	}
}

func TestLoadFromMissing(t *testing.T) {
	s, err := LoadFrom(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Servers) != 0 || s.LastServer != "" {
		t.Fatalf("store = %+v", s)
	}
}
