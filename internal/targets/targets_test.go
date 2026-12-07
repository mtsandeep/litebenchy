package targets

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveListDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "litebenchy", "targets.json")
	if err := SaveTo(path, "prod-api", Target{
		URL: "https://api.example.com/items", Label: "prod", Method: "POST",
		Headers: []string{"Authorization: Bearer x"}, Basic: "u:p",
	}); err != nil {
		t.Fatal(err)
	}
	if err := SaveTo(path, "staging", Target{URL: "https://staging.example.com", Method: "GET"}); err != nil {
		t.Fatal(err)
	}
	list, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "prod-api" || list[1].Name != "staging" {
		t.Fatalf("list = %+v", list)
	}
	if list[0].Target.URL != "https://api.example.com/items" || len(list[0].Target.Headers) != 1 {
		t.Fatalf("target = %+v", list[0].Target)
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
	if err := DeleteFrom(path, "prod-api"); err != nil {
		t.Fatal(err)
	}
	list, err = LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "staging" {
		t.Fatalf("list after delete = %+v", list)
	}
	if err := DeleteFrom(path, "staging"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file should be removed, stat err = %v", err)
	}
}

func TestMissingFileAndEmptyName(t *testing.T) {
	list, err := LoadFrom(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
	if err := SaveTo(filepath.Join(t.TempDir(), "x.json"), "  ", Target{}); err == nil {
		t.Fatal("empty name should fail")
	}
}
