package suite

import (
	"strings"
	"testing"
)

func TestSuiteCounts(t *testing.T) {
	if got := len(TableA()); got != 5 {
		t.Fatalf("TableA = %d, want 5", got)
	}
	if got := len(TableB()); got != 6 {
		t.Fatalf("TableB = %d, want 6", got)
	}
	if got := len(All()); got != 11 {
		t.Fatalf("All = %d, want 11", got)
	}
	if got := len(AllStacksAllDBs()); got != 35 {
		t.Fatalf("AllStacksAllDBs = %d, want 35", got)
	}
}

func TestCellIDsAndCompose(t *testing.T) {
	cell := TableB()[0]
	if cell.Label != "go:sqlite:read" {
		t.Fatalf("label = %q", cell.Label)
	}
	if cell.ProjectID() != "bench-go-sqlite-read" {
		t.Fatalf("project id = %q", cell.ProjectID())
	}
	c := Compose(cell)
	for _, want := range []string{"mtsandeep/litebenchy:go", "DB_ENGINE: sqlite", "bench-data:/data", "litebin.public"} {
		if !strings.Contains(c, want) {
			t.Fatalf("sqlite compose missing %q:\n%s", want, c)
		}
	}
	if Compose(TableA()[0]) != "" {
		t.Fatal("no-db cell should not produce a compose")
	}
	my := Compose(newDB("go", "mysql", "write"))
	for _, want := range []string{"mysql:8.4", "DB_PORT: \"3306\"", "depends_on"} {
		if !strings.Contains(my, want) {
			t.Fatalf("mysql compose missing %q:\n%s", want, my)
		}
	}
}

func TestTestURL(t *testing.T) {
	got := TestURL("192-0-2-10.sslip.io/", "bench-go", "/hello")
	want := "https://bench-go.192-0-2-10.sslip.io/hello"
	if got != want {
		t.Fatalf("TestURL = %q, want %q", got, want)
	}
}
