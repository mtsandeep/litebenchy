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

// Modes are the database workloads the fixture apps expose.
var Modes = []string{"read", "write"}

// HeavyMode is the no-database CPU + payload workload.
const HeavyMode = "heavy"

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
		// Heavy starts low because the ~50 ms /heavy request saturates a
		// 1 vCPU box at single-digit VU counts.
		{Name: "Heavy", SLAms: 1000, Think: 0.2, RealThink: 5, VUs: []int{1, 2, 4, 8, 16, 32, 64}, Duration: "10s", Reps: 1, SampleLimit: 16},
	}
}

// Phase is one measured workload inside a deployment.
type Phase struct {
	Mode   string // read, write
	Path   string
	Method string
}

// Cell is one benchmark cell. A combined cell deploys once and runs every
// phase against the same container.
type Cell struct {
	Stack  string
	DB     string
	Mode   string // hello, read, write; empty for a combined cell
	Label  string
	Image  string
	Path   string
	Method string
	Phases []Phase
}

// Runs is the number of measured workloads this cell produces.
func (c Cell) Runs() int {
	if len(c.Phases) > 0 {
		return len(c.Phases)
	}
	return 1
}

// ImageVersion is set by the CLI from the release tag (e.g. v0.1.0). Release
// builds use the pinned `stack-v0.1.0` tags; dev builds use floating stack tags.
var ImageVersion string

func imageFor(stack string) string {
	v := strings.TrimSpace(ImageVersion)
	if v != "" && v != "dev" {
		return ImageRepo + ":" + stack + "-" + v
	}
	return ImageRepo + ":" + stack
}

func newNoDB(stack string) Cell {
	return Cell{
		Stack: stack, DB: "none", Mode: "hello",
		Label: stack + ":none", Image: imageFor(stack),
		Path: "/hello", Method: "GET",
	}
}

// newHeavy is the no-database CPU + payload workload. It uses the same image
// and deployment as the no-DB cell; only the measured path changes.
func newHeavy(stack string) Cell {
	return Cell{
		Stack: stack, DB: "none", Mode: HeavyMode,
		Label: stack + ":" + HeavyMode, Image: imageFor(stack),
		Path: "/heavy", Method: "GET",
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

// newCombinedDB deploys one container per stack × database and measures read
// and write against it in sequence.
func newCombinedDB(stack, db string) Cell {
	return Cell{
		Stack: stack, DB: db,
		Label: stack + ":" + db, Image: imageFor(stack),
		Phases: []Phase{newPhase("read"), newPhase("write")},
	}
}

func newPhase(mode string) Phase {
	path := "/db?id={id}"
	if mode == "write" {
		path = "/write"
	}
	return Phase{Mode: mode, Path: path, Method: methodFor(mode)}
}

// Custom builds a matrix from the selected stacks, databases, and modes.
// hello and heavy add one no-database cell per stack. combine runs every
// selected mode in one deployment per stack × database; otherwise each mode
// gets its own.
func Custom(stacks, dbs, modes []string, hello, heavy, combine bool) []Cell {
	out := make([]Cell, 0)
	for _, stack := range stacks {
		if hello {
			out = append(out, newNoDB(stack))
		}
		if heavy {
			out = append(out, newHeavy(stack))
		}
		for _, db := range dbs {
			if combine {
				if len(modes) == 0 {
					continue
				}
				phases := make([]Phase, 0, len(modes))
				for _, mode := range modes {
					phases = append(phases, newPhase(mode))
				}
				out = append(out, Cell{
					Stack: stack, DB: db, Label: stack + ":" + db,
					Image: imageFor(stack), Phases: phases,
				})
				continue
			}
			for _, mode := range modes {
				out = append(out, newDB(stack, db, mode))
			}
		}
	}
	return out
}

// QuickCell is the one-click Litebenchy deployment: Go with SQLite, so the
// same container can serve the light, DB, and heavy phases.
func QuickCell() Cell {
	return Cell{
		Stack: "go", DB: "sqlite", Mode: "quick",
		Label: "quick", Image: imageFor("go"),
	}
}

// Heavy is Table C: every stack on the no-database CPU + payload workload.
func Heavy() []Cell {
	out := make([]Cell, 0, len(Stacks))
	for _, s := range Stacks {
		out = append(out, newHeavy(s))
	}
	return out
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

// CombinedTableB is Go against each database, one deployment per database
// with read and write measured in the same container.
func CombinedTableB() []Cell {
	out := make([]Cell, 0, len(DBs))
	for _, db := range DBs {
		out = append(out, newCombinedDB("go", db))
	}
	return out
}

// CombinedAll is Table A plus the combined Table B.
func CombinedAll() []Cell {
	out := append([]Cell{}, TableA()...)
	out = append(out, CombinedTableB()...)
	return out
}

// CombinedAllStacksAllDBs is every stack with no DB plus one deployment per
// stack × DB, each measuring read and write in the same container. It keeps
// the same 35 measurements as AllStacksAllDBs with 20 deployments.
func CombinedAllStacksAllDBs() []Cell {
	out := make([]Cell, 0, len(Stacks)*(1+len(DBs)))
	for _, s := range Stacks {
		out = append(out, newNoDB(s))
		for _, db := range DBs {
			out = append(out, newCombinedDB(s, db))
		}
	}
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

// ProjectID is the DNS-safe LiteBin project id for a cell.
func (c Cell) ProjectID() string {
	id := "bench-" + c.Stack
	if c.DB != "none" {
		id += "-" + c.DB
		if c.Mode != "" {
			id += "-" + c.Mode
		}
	} else if c.Mode == HeavyMode {
		id += "-" + HeavyMode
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
	// LiteBin ignores Compose `expose:` for routing; container-only `ports:`
	// is what registers the public port and lets the waker mark the cell ready.
	b.WriteString("    ports:\n")
	b.WriteString("      - \"8080\"\n")
	b.WriteString("    labels:\n")
	b.WriteString("      litebin.public: \"true\"\n")
	b.WriteString("    environment:\n")
	b.WriteString("      DB_ENGINE: " + c.DB + "\n")
	if c.DB == "sqlite" {
		b.WriteString("      DB_PATH: /data/bench.db\n")
		b.WriteString("      DB_POOL: \"20\"\n")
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
		b.WriteString("        condition: service_healthy\n")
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
		b.WriteString("    healthcheck:\n")
		b.WriteString("      test: [\"CMD-SHELL\", \"mysqladmin ping -h 127.0.0.1 -ubench -pbench --silent\"]\n")
		b.WriteString("      interval: 2s\n")
		b.WriteString("      timeout: 3s\n")
		b.WriteString("      retries: 30\n")
		b.WriteString("      start_period: 10s\n")
		b.WriteString("    volumes:\n")
		b.WriteString("      - bench-db:/var/lib/mysql\n")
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
		b.WriteString("      - max_connections=151\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - synchronous_commit=on\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - fsync=on\n")
		b.WriteString("      - -c\n")
		b.WriteString("      - max_wal_size=256MB\n")
		b.WriteString("    healthcheck:\n")
		b.WriteString("      test: [\"CMD-SHELL\", \"pg_isready -U bench -d bench\"]\n")
		b.WriteString("      interval: 2s\n")
		b.WriteString("      timeout: 3s\n")
		b.WriteString("      retries: 30\n")
		b.WriteString("      start_period: 5s\n")
		b.WriteString("    volumes:\n")
		b.WriteString("      - bench-db:/var/lib/postgresql/data\n")
	}

	if c.DB == "sqlite" {
		b.WriteString("\nvolumes:\n")
		b.WriteString("  bench-data:\n")
	} else if c.DB == "mysql" || c.DB == "postgres" {
		// Use a named volume instead of the image's anonymous VOLUME so
		// LiteBin can track and delete it with the project.
		b.WriteString("\nvolumes:\n")
		b.WriteString("  bench-db:\n")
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
		case c.Mode == HeavyMode:
			out["heavy"]++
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
		if c.Mode == HeavyMode {
			return fmt.Sprintf("%s — heavy (CPU + payload)", c.Stack)
		}
		return fmt.Sprintf("%s — no DB", c.Stack)
	}
	return fmt.Sprintf("%s + %s — %s", c.Stack, c.DB, c.Mode)
}
