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
	if got := len(CombinedTableB()); got != 3 {
		t.Fatalf("CombinedTableB = %d, want 3 deployments", got)
	}
	if got := len(CombinedAll()); got != 8 {
		t.Fatalf("CombinedAll = %d, want 8 deployments", got)
	}
	if got := len(CombinedAllStacksAllDBs()); got != 20 {
		t.Fatalf("CombinedAllStacksAllDBs = %d, want 20 deployments", got)
	}
	runs := 0
	for _, c := range CombinedAllStacksAllDBs() {
		runs += c.Runs()
	}
	if runs != 35 {
		t.Fatalf("combined runs = %d, want 35", runs)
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
	for _, want := range []string{"mtsandeep/litebenchy:go", "DB_ENGINE: sqlite", "bench-data:/data", "litebin.public", "ports:", "\"8080\""} {
		if !strings.Contains(c, want) {
			t.Fatalf("sqlite compose missing %q:\n%s", want, c)
		}
	}
	if strings.Contains(c, "expose:") {
		t.Fatalf("sqlite compose should not use expose (LiteBin ignores it for routing):\n%s", c)
	}
	if Compose(TableA()[0]) != "" {
		t.Fatal("no-db cell should not produce a compose")
	}
	combined := CombinedAllStacksAllDBs()[1]
	if combined.Label != "go:sqlite" || combined.ProjectID() != "bench-go-sqlite" {
		t.Fatalf("combined cell = %q / %q", combined.Label, combined.ProjectID())
	}
	if len(combined.Phases) != 2 || combined.Phases[0].Mode != "read" || combined.Phases[1].Mode != "write" {
		t.Fatalf("combined phases = %+v", combined.Phases)
	}
	cc := Compose(combined)
	if !strings.Contains(cc, "ports:") || strings.Contains(cc, "expose:") {
		t.Fatalf("combined compose should use ports:\n%s", cc)
	}

	my := Compose(newDB("go", "mysql", "write"))
	for _, want := range []string{"mysql:8.4", "DB_PORT: \"3306\"", "depends_on", "condition: service_healthy", "mysqladmin ping", "bench-db:/var/lib/mysql", "bench-db:"} {
		if !strings.Contains(my, want) {
			t.Fatalf("mysql compose missing %q:\n%s", want, my)
		}
	}
	pg := Compose(newDB("go", "postgres", "read"))
	for _, want := range []string{"postgres:17", "DB_PORT: \"5432\"", "condition: service_healthy", "pg_isready -U bench -d bench", "bench-db:/var/lib/postgresql/data", "bench-db:"} {
		if !strings.Contains(pg, want) {
			t.Fatalf("postgres compose missing %q:\n%s", want, pg)
		}
	}
}

func TestCustomMatrix(t *testing.T) {
	all := Custom(Stacks, DBs, Modes, true, false)
	if len(all) != 35 {
		t.Fatalf("custom separate = %d, want 35", len(all))
	}
	combined := Custom(Stacks, DBs, Modes, true, true)
	if len(combined) != 20 {
		t.Fatalf("custom combined = %d, want 20", len(combined))
	}
	var sqliteCombined Cell
	for _, c := range combined {
		if c.Label == "go:sqlite" {
			sqliteCombined = c
		}
	}
	if len(sqliteCombined.Phases) != 2 {
		t.Fatalf("custom combined sqlite phases = %+v", sqliteCombined.Phases)
	}
	if sqliteCombined.ProjectID() != "bench-go-sqlite" {
		t.Fatalf("custom combined project = %q", sqliteCombined.ProjectID())
	}

	one := Custom([]string{"go"}, []string{"sqlite"}, []string{"read"}, false, false)
	if len(one) != 1 || one[0].Label != "go:sqlite:read" || one[0].ProjectID() != "bench-go-sqlite-read" {
		t.Fatalf("custom one = %+v", one)
	}
	oneCombined := Custom([]string{"go"}, []string{"sqlite"}, Modes, false, true)
	if len(oneCombined) != 1 || len(oneCombined[0].Phases) != 2 {
		t.Fatalf("custom one combined = %+v", oneCombined)
	}
	if len(Custom([]string{"go"}, nil, nil, true, false)) != 1 {
		t.Fatal("hello-only custom matrix should produce one cell per stack")
	}
	if len(Custom([]string{"go"}, nil, nil, false, false)) != 0 {
		t.Fatal("empty custom matrix should produce no cells")
	}
}

func TestPinnedImageTag(t *testing.T) {
	old := ImageVersion
	defer func() { ImageVersion = old }()

	ImageVersion = "v9.9.9"
	if got := newNoDB("go").Image; got != "mtsandeep/litebenchy:go-v9.9.9" {
		t.Fatalf("pinned image = %q", got)
	}
	ImageVersion = "dev"
	if got := newNoDB("go").Image; got != "mtsandeep/litebenchy:go" {
		t.Fatalf("dev image = %q", got)
	}
}

func TestTestURL(t *testing.T) {
	got := TestURL("192-0-2-10.sslip.io/", "bench-go", "/hello")
	want := "https://bench-go.192-0-2-10.sslip.io/hello"
	if got != want {
		t.Fatalf("TestURL = %q, want %q", got, want)
	}
}
