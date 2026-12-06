package suite

import (
	"fmt"
	"strings"
)

// ImageRepo is the Docker Hub repository with one tag per stack.
const ImageRepo = "mtsandeep/litebenchy"

// Stacks are the runtime floors used by the benchmark.
var Stacks = []string{"go", "rust", "node", "python", "php"}

// DBs are the database engines used by the benchmark.
var DBs = []string{"sqlite", "mysql", "postgres"}

// Profile is a reusable load-test profile.
type Profile struct {
	Name        string
	SLAms       int
	Think       float64
	RealThink   float64
	VUs         []int
	Duration    string
	Reps        int
	SampleLimit int
}

// Profiles returns the built-in profiles.
func Profiles() []Profile {
	return []Profile{
		{Name: "Smoke", SLAms: 1000, Think: 0.2, RealThink: 5, VUs: []int{10, 25, 50}, Duration: "3s", Reps: 1, SampleLimit: 16},
		{Name: "Standard", SLAms: 1000, Think: 0.2, RealThink: 5, VUs: []int{10, 25, 50, 100}, Duration: "10s", Reps: 3, SampleLimit: 16},
		{Name: "Full", SLAms: 1000, Think: 0.2, RealThink: 5, VUs: []int{10, 25, 50, 100, 200}, Duration: "10s", Reps: 3, SampleLimit: 16},
	}
}

// Cell is one benchmark cell.
type Cell struct {
	Stack  string
	DB     string
	Mode   string // hello, read, write
	Label  string
	Image  string
	Path   string
	Method string
}

func imageFor(stack string) string { return ImageRepo + ":" + stack }

func newNoDB(stack string) Cell {
	return Cell{
		Stack: stack, DB: "none", Mode: "hello",
		Label: stack + ":none", Image: imageFor(stack),
		Path: "/hello", Method: "GET",
	}
}

func newDB(stack, db, mode string) Cell {
	path := "/db?id={id}"
	if mode == "write" {
		path = "/write"
	}
	return Cell{
		Stack: stack, DB: db, Mode: mode,
		Label: stack + ":" + db + ":" + mode, Image: imageFor(stack),
		Path: path, Method: methodFor(mode),
	}
}

func methodFor(mode string) string {
	if mode == "write" {
		return "POST"
	}
	return "GET"
}

// TableA is all stacks with no database.
func TableA() []Cell {
	out := make([]Cell, 0, len(Stacks))
	for _, s := range Stacks {
		out = append(out, newNoDB(s))
	}
	return out
}

// TableB is Go against each database, read and write.
func TableB() []Cell {
	out := make([]Cell, 0, len(DBs)*2)
	for _, db := range DBs {
		out = append(out, newDB("go", db, "read"))
		out = append(out, newDB("go", db, "write"))
	}
	return out
}

// All is Table A plus Table B.
func All() []Cell {
	out := append([]Cell{}, TableA()...)
	out = append(out, TableB()...)
	return out
}

// AllStacksAllDBs is every stack with no DB plus every stack × DB × read/write.
func AllStacksAllDBs() []Cell {
	out := make([]Cell, 0, len(Stacks)*(1+len(DBs)*2))
	for _, s := range Stacks {
		out = append(out, newNoDB(s))
		for _, db := range DBs {
			out = append(out, newDB(s, db, "read"), newDB(s, db, "write"))
		}
	}
	return out
}

// Custom builds cells for the selected stacks, databases, and modes. When
// hello is true it includes one no-database cell per stack.
func Custom(stacks, dbs, modes []string, hello bool) []Cell {
	out := make([]Cell, 0, len(stacks)*(len(dbs)*len(modes)+1))
	for _, s := range stacks {
		if hello {
			out = append(out, newNoDB(s))
		}
		for _, db := range dbs {
			for _, mode := range modes {
				out = append(out, newDB(s, db, mode))
			}
		}
	}
	return out
}

// ProjectID is the DNS-safe LiteBin project id for a cell.
func (c Cell) ProjectID() string {
	id := "bench-" + c.Stack
	if c.DB != "none" {
		id += "-" + c.DB
		if c.Mode != "" {
			id += "-" + c.Mode
		}
	}
	id = strings.ToLower(id)
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// Compose returns the LiteBin compose YAML for a DB cell, or "" for a no-DB cell.
func Compose(c Cell) string {
	if c.DB == "none" {
		return ""
	}

	var b strings.Builder
	b.WriteString("services:\n")
	b.WriteString("  app:\n")
	b.WriteString("    image: " + c.Image + "\n")
	b.WriteString("    expose:\n")
	b.WriteString("      - \"8080\"\n")
	b.WriteString("    labels:\n")
	b.WriteString("      litebin.public: \"true\"\n")
	b.WriteString("    environment:\n")
	b.WriteString("      DB_ENGINE: " + c.DB + "\n")
	if c.DB == "sqlite" {
		b.WriteString("      DB_PATH: /data/bench.db\n")
		b.WriteString("      DB_POOL: \"8\"\n")
		b.WriteString("    volumes:\n")
		b.WriteString("      - bench-data:/data\n")
	} else {
		b.WriteString("      DB_HOST: db\n")
		b.WriteString("      DB_PORT: \"" + dbPort(c.DB) + "\"\n")
		b.WriteString("      DB_USER: bench\n")
		b.WriteString("      DB_PASS: bench\n")
		b.WriteString("      DB_NAME: bench\n")
		b.WriteString("      DB_POOL: \"20\"\n")
		b.WriteString("    depends_on:\n")
		b.WriteString("      db:\n")
		b.WriteString("        condition: service_started\n")
	}

	if c.DB == "mysql" {
		b.WriteString("\n  db:\n")
		b.WriteString("    image: mysql:8.4\n")
		b.WriteString("    environment:\n")
		b.WriteString("      MYSQL_DATABASE: bench\n")
		b.WriteString("      MYSQL_USER: bench\n")
		b.WriteString("      MYSQL_PASSWORD: bench\n")
		b.WriteString("      MYSQL_ROOT_PASSWORD: benchroot\n")
		b.WriteString("    command:\n")
		b.WriteString("      - --innodb-buffer-pool-size=64M\n")
		b.WriteString("      - --innodb-redo-log-capacity=32M\n")
		b.WriteString("      - --innodb-flush-log-at-trx-commit=1\n")
		b.WriteString("      - --performance-schema=OFF\n")
		b.WriteString("      - --max-connections=100\n")
	}
	if c.DB == "postgres" {
		b.WriteString("\n  db:\n")
		b.WriteString("    image: postgres:17\n")
		b.WriteString("    environment:\n")
		b.WriteString("      POSTGRES_DB: bench\n")
		b.WriteString("      POSTGRES_USER: bench\n")
		b.WriteString("      POSTGRES_PASSWORD: bench\n")
		b.WriteString("    command:\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - shared_buffers=64MB\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - max_connections=100\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - synchronous_commit=on\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - fsync=on\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - max_wal_size=256MB\n")
	}

	if c.DB == "sqlite" {
		b.WriteString("\nvolumes:\n")
		b.WriteString("  bench-data:\n")
	}
	return b.String()
}

func dbPort(db string) string {
	if db == "postgres" {
		return "5432"
	}
	return "3306"
}

// TestURL joins a project id to the platform domain.
func TestURL(domain, projectID, path string) string {
	domain = strings.TrimSuffix(strings.TrimSpace(domain), "/")
	domain = strings.TrimPrefix(domain, "https://")
	domain = strings.TrimPrefix(domain, "http://")
	return "https://" + projectID + "." + domain + path
}

// CountByKind returns a small summary for the review screen.
func CountByKind(cells []Cell) map[string]int {
	out := map[string]int{}
	for _, c := range cells {
		switch {
		case c.DB == "none":
			out["no-db"]++
		case c.Mode == "read":
			out["reads"]++
		case c.Mode == "write":
			out["writes"]++
		}
	}
	return out
}

// Describe is a short human label.
func (c Cell) Describe() string {
	if c.DB == "none" {
		return fmt.Sprintf("%s — no DB", c.Stack)
	}
	return fmt.Sprintf("%s + %s — %s", c.Stack, c.DB, c.Mode)
}
