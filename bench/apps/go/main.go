package main

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

type helloResp struct {
	OK      bool   `json:"ok"`
	Runtime string `json:"runtime"`
	Message string `json:"message"`
	Work    *work  `json:"work,omitempty"`
	TS      int64  `json:"ts"`
}

type work struct {
	SumSquares int64  `json:"sum_squares"`
	SHA256     string `json:"sha256"`
	Reversed   string `json:"reversed"`
	Numbers    []int  `json:"numbers"`
}

type heavyResp struct {
	OK      bool       `json:"ok"`
	Runtime string     `json:"runtime"`
	Mode    string     `json:"mode"`
	Work    *heavyWork `json:"work"`
	TS      int64      `json:"ts"`
}

// heavyWork is a deterministic CPU + payload bundle. Every stack hashes the
// same 64 KiB buffer for the same number of rounds and returns the same bytes,
// so results stay comparable and verifiable.
type heavyWork struct {
	Rounds  int    `json:"rounds"`
	Bytes   int    `json:"bytes"`
	SHA256  string `json:"sha256"`
	Payload string `json:"payload"`
}

type item struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Payload string `json:"payload"`
}

const (
	tableSQL = `CREATE TABLE IF NOT EXISTS items (
		id BIGINT PRIMARY KEY,
		name VARCHAR(64) NOT NULL,
		payload VARCHAR(512) NOT NULL
	)`
	rows = 10000

	heavyBytes   = 65536
	heavyRounds  = 1024
	heavyPayload = 16384
	heavyPattern = "litebenchy-heavy-"
)

//go:embed home.html
var homeHTML string

var (
	db             *sql.DB
	placeholders   = []string{"?", "?", "?"}
	queryByID      = "SELECT id, name, payload FROM items WHERE id = ?"
	runtimeName    = "go"
	forcedEngine   string
	writeDDL       string
	insertWrite    string
	writeReturning bool
	dbPool         int
	info           runtimeInfo
)

type runtimeInfo struct {
	Runtime        string `json:"runtime"`
	CPU            int    `json:"cpu"`
	Workers        int    `json:"workers"`
	Concurrency    string `json:"concurrency"`
	PoolPerWorker  int    `json:"pool_per_worker"`
	PoolTotal      int    `json:"pool_total"`
	Database       string `json:"database"`
	MaxConnections int    `json:"max_connections"`
	CPULimit       string `json:"cpu_limit"`
	MemoryLimit    string `json:"memory_limit"`
}

func main() {
	runtimeName = "go " + strings.TrimPrefix(runtime.Version(), "go")
	forcedEngine = strings.ToLower(strings.TrimSpace(os.Getenv("DB_ENGINE")))
	if forcedEngine == "" {
		forcedEngine = "none"
	}

	if forcedEngine != "none" {
		if err := initDBWithRetry(); err != nil {
			log.Fatalf("db init: %v", err)
		}
		if err := seed(); err != nil {
			log.Fatalf("seed: %v", err)
		}
		log.Printf("seeded %d rows (engine=%s)", rows, forcedEngine)
	}
	info = gatherInfo()

	mux := http.NewServeMux()
	mux.HandleFunc("/hello", handleHello)
	mux.HandleFunc("/heavy", handleHeavy)
	mux.HandleFunc("/db", handleDB)
	mux.HandleFunc("/write", handleWrite)
	mux.HandleFunc("/info", handleInfo)
	mux.HandleFunc("/", handleHome)
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on :%s (engine=%s)", port, forcedEngine)
	log.Fatal(srv.ListenAndServe())
}

func handleHello(w http.ResponseWriter, r *http.Request) {
	withWork := r.URL.Query().Get("work") != "0"
	resp := helloResp{
		OK:      true,
		Runtime: runtimeName,
		Message: "hello, world",
		TS:      time.Now().UnixMilli(),
	}
	if withWork {
		resp.Work = computeWork()
	}
	writeJSON(w, resp)
}

func handleHeavy(w http.ResponseWriter, r *http.Request) {
	rounds := heavyRoundCount(r.URL.Query().Get("rounds"))
	writeJSON(w, heavyResp{
		OK:      true,
		Runtime: runtimeName,
		Mode:    "heavy",
		Work:    computeHeavy(rounds),
		TS:      time.Now().UnixMilli(),
	})
}

func heavyRoundCount(s string) int {
	n := heavyRounds
	if v, err := strconv.Atoi(s); err == nil {
		n = v
	}
	if n < 1 {
		n = 1
	}
	if n > 4096 {
		n = 4096
	}
	return n
}

// computeHeavy does rounds of sha256(acc || buffer) over a fixed 64 KiB buffer,
// then returns a deterministic 16 KiB payload derived from the final digest.
func computeHeavy(rounds int) *heavyWork {
	buf := make([]byte, heavyBytes)
	for i := range buf {
		buf[i] = heavyPattern[i%len(heavyPattern)]
	}
	sum := sha256.Sum256(buf)
	acc := sum[:]
	for i := 0; i < rounds; i++ {
		h := sha256.New()
		h.Write(acc)
		h.Write(buf)
		acc = h.Sum(nil)
	}
	hexSum := hex.EncodeToString(acc)
	unit := hexSum + ","
	reps := (heavyPayload + len(unit) - 1) / len(unit)
	return &heavyWork{
		Rounds:  rounds,
		Bytes:   heavyBytes,
		SHA256:  hexSum[:16],
		Payload: strings.Repeat(unit, reps)[:heavyPayload],
	}
}

func handleDB(w http.ResponseWriter, r *http.Request) {
	if db == nil {
		http.Error(w, "no db configured", http.StatusServiceUnavailable)
		return
	}
	id := int64(1)
	if s := r.URL.Query().Get("id"); s != "" {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			id = v
		}
	}
	var it item
	err := db.QueryRowContext(r.Context(), queryByID, id).Scan(&it.ID, &it.Name, &it.Payload)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, it)
}

func handleHome(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, homePage())
}

func homePage() string {
	icons := iconSpan("go", "Go")
	facts := fact("runtime", html.EscapeString(runtimeName))
	rows := rowGet("/hello", "5-op unit-of-work bundle") +
		rowGet("/hello?work=0", "JSON only · pure HTTP floor") +
		rowGet("/heavy", "CPU + payload heavy workload")
	count := "04"

	if forcedEngine != "none" {
		slug, label := dbIcon(forcedEngine)
		if slug != "" {
			icons += `<span class="plus">+</span>` + iconSpan(slug, label)
			facts += fact("database", label)
		}
		facts += fact("seeded rows", "10,000")
		rows += rowGet(fmt.Sprintf("/db?id=%d", randomItemID()), "read one row from items") +
			rowPost("/write", "insert one durable row")
		count = "06"
	}

	facts += `<div class="fact"><span class="k">status</span><span class="v ready">ready</span></div>` +
		`<div class="fact"><span class="k">docs</span><span class="v"><a href="https://litebenchy.e4dx.com" target="_blank" rel="noreferrer">litebenchy.e4dx.com ↗</a></span></div>`
	rows += rowGet("/health", "readiness check")

	page := homeHTML
	page = strings.ReplaceAll(page, "{{ICONS}}", icons)
	page = strings.ReplaceAll(page, "{{FACTS}}", facts)
	page = strings.ReplaceAll(page, "{{ROWS}}", rows)
	page = strings.ReplaceAll(page, "{{CONFIG}}", configHTML())
	page = strings.ReplaceAll(page, "{{COUNT}}", count)
	return page
}

func handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, info)
}

func gatherInfo() runtimeInfo {
	i := runtimeInfo{
		Runtime:     runtimeName,
		CPU:         runtime.NumCPU(),
		Workers:     runtime.GOMAXPROCS(0),
		CPULimit:    cgroupCPULimit(),
		MemoryLimit: cgroupMemoryLimit(),
	}
	i.Concurrency = fmt.Sprintf("GOMAXPROCS %d", i.Workers)
	if forcedEngine == "none" {
		i.Database = "none"
		return i
	}
	i.PoolPerWorker = dbPool
	i.PoolTotal = dbPool
	i.Database, i.MaxConnections = dbIdentity()
	return i
}

func dbIdentity() (string, int) {
	switch forcedEngine {
	case "sqlite":
		var v string
		if err := db.QueryRow("SELECT sqlite_version()").Scan(&v); err == nil {
			return "sqlite " + v, 0
		}
		return "sqlite", 0
	case "postgres":
		var v string
		_ = db.QueryRow("SHOW server_version").Scan(&v)
		var mc int
		_ = db.QueryRow("SHOW max_connections").Scan(&mc)
		return "postgres " + firstField(v), mc
	case "mysql":
		var v string
		_ = db.QueryRow("SELECT VERSION()").Scan(&v)
		var name string
		var mc int
		_ = db.QueryRow("SHOW VARIABLES LIKE 'max_connections'").Scan(&name, &mc)
		return "mysql " + firstField(v), mc
	}
	return "none", 0
}

func firstField(s string) string {
	if i := strings.IndexAny(s, " -"); i > 0 {
		return s[:i]
	}
	return s
}

func configHTML() string {
	items := []string{
		configItem("cpu", fmt.Sprintf("%d visible cores", info.CPU)),
		configItem("workers", info.Concurrency),
	}
	if info.Database == "none" {
		items = append(items, configItem("db pool", "n/a"), configItem("database", "none"))
	} else {
		items = append(items, configItem("db pool", poolText(info)), configItem("database", dbText(info)))
	}
	items = append(items, configItem("limits", info.CPULimit+" cpu · "+info.MemoryLimit+" mem"))
	return strings.Join(items, "")
}

func configItem(k, v string) string {
	return `<div class="cfg-item"><span class="k">` + k + `</span><span class="v">` + html.EscapeString(v) + `</span></div>`
}

func poolText(i runtimeInfo) string {
	if i.PoolTotal == 0 {
		return "n/a"
	}
	if i.PoolPerWorker == i.PoolTotal {
		return fmt.Sprintf("%d / process · %d total", i.PoolPerWorker, i.PoolTotal)
	}
	return fmt.Sprintf("%d / worker · %d total", i.PoolPerWorker, i.PoolTotal)
}

func dbText(i runtimeInfo) string {
	if strings.HasPrefix(i.Database, "sqlite") {
		return i.Database + " · single writer"
	}
	if i.MaxConnections > 0 {
		return fmt.Sprintf("%s · %d max conns", i.Database, i.MaxConnections)
	}
	return i.Database
}

func readTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func cgroupCPULimit() string {
	if v := readTrim("/sys/fs/cgroup/cpu.max"); v != "" {
		f := strings.Fields(v)
		if len(f) == 2 {
			if f[0] == "max" {
				return "unlimited"
			}
			q, e1 := strconv.ParseFloat(f[0], 64)
			p, e2 := strconv.ParseFloat(f[1], 64)
			if e1 == nil && e2 == nil && q > 0 && p > 0 {
				return fmt.Sprintf("%.2g cores", q/p)
			}
		}
	}
	if q := readTrim("/sys/fs/cgroup/cpu/cpu.cfs_quota_us"); q != "" && q != "-1" {
		qv, e1 := strconv.ParseFloat(q, 64)
		pv, e2 := strconv.ParseFloat(readTrim("/sys/fs/cgroup/cpu/cpu.cfs_period_us"), 64)
		if e1 == nil && e2 == nil && qv > 0 && pv > 0 {
			return fmt.Sprintf("%.2g cores", qv/pv)
		}
	}
	return "unlimited"
}

func cgroupMemoryLimit() string {
	for _, path := range []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"} {
		v := readTrim(path)
		if v == "" {
			continue
		}
		if v == "max" {
			return "unlimited"
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 && n < 1<<60 {
			return fmt.Sprintf("%d MB", n/(1024*1024))
		}
	}
	return "unlimited"
}

func iconSpan(slug, label string) string {
	return `<img src="https://cdn.simpleicons.org/` + slug + `/f8f2e7" alt="` + label + `" title="` + label + `">`
}

func fact(key, value string) string {
	return `<div class="fact"><span class="k">` + key + `</span><span class="v">` + value + `</span></div>`
}

// randomItemID picks a row that exists in the seeded table so a home-page
// refresh tests a different key each time.
func randomItemID() int { return rand.IntN(rows) + 1 }

func rowGet(path, desc string) string {
	return `<a class="row" href="` + path + `"><span class="no"></span><span class="m">GET</span><span class="path">` + path + `</span><span class="leader"></span><span class="desc">` + desc + `</span><span class="act">→</span></a>`
}

func rowPost(path, desc string) string {
	return `<form class="row" method="post" action="` + path + `"><span class="no"></span><span class="m post">POST</span><span class="path">` + path + `</span><span class="leader"></span><span class="desc">` + desc + `</span><button class="act" type="submit" aria-label="Run POST ` + path + `">→</button></form>`
}

func dbIcon(db string) (string, string) {
	switch db {
	case "sqlite":
		return "sqlite", "SQLite"
	case "mysql":
		return "mysql", "MySQL"
	case "postgres":
		return "postgresql", "PostgreSQL"
	}
	return "", ""
}

func handleWrite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if db == nil {
		http.Error(w, "no db configured", http.StatusServiceUnavailable)
		return
	}
	ts := time.Now().UnixMilli()
	payload := "litebenchy-write"
	var id int64
	var err error
	if writeReturning {
		err = db.QueryRowContext(r.Context(), insertWrite, ts, payload).Scan(&id)
	} else {
		var res sql.Result
		res, err = db.ExecContext(r.Context(), insertWrite, ts, payload)
		if err == nil {
			id, err = res.LastInsertId()
		}
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "id": id})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func computeWork() *work {
	var sum int64
	for i := int64(1); i <= 1000; i++ {
		sum += i * i
	}
	h := sha256.Sum256([]byte("litebenchy"))
	nums := make([]int, 10)
	for i := 0; i < 10; i++ {
		nums[i] = (i + 1) * 2
	}
	return &work{
		SumSquares: sum,
		SHA256:     hex.EncodeToString(h[:])[:16],
		Reversed:   reverse("hello, world"),
		Numbers:    nums,
	}
}

func reverse(s string) string {
	b := []byte(s)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

func initDBWithRetry() error {
	deadline := time.Now().Add(60 * time.Second)
	for {
		err := initDB()
		if err == nil {
			return nil
		}
		if db != nil {
			_ = db.Close()
			db = nil
		}
		if time.Now().After(deadline) {
			return err
		}
		log.Printf("db not ready (engine=%s): %v", forcedEngine, err)
		time.Sleep(time.Second)
	}
}

func initDB() error {
	pool := 20
	if s := os.Getenv("DB_POOL"); s != "" {
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			pool = v
		}
	}
	dbPool = pool

	var err error
	switch forcedEngine {
	case "sqlite":
		path := envOr("DB_PATH", "/data/bench.db")
		dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)"
		writeDDL = "CREATE TABLE IF NOT EXISTS writes (id INTEGER PRIMARY KEY AUTOINCREMENT, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)"
		insertWrite = "INSERT INTO writes (ts, payload) VALUES (?, ?)"
		writeReturning = false
		db, err = sql.Open("sqlite", dsn)
	case "postgres":
		placeholders = []string{"$1", "$2", "$3"}
		queryByID = "SELECT id, name, payload FROM items WHERE id = $1"
		writeDDL = "CREATE TABLE IF NOT EXISTS writes (id BIGSERIAL PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)"
		insertWrite = "INSERT INTO writes (ts, payload) VALUES ($1, $2) RETURNING id"
		writeReturning = true
		db, err = sql.Open("pgx", buildDSN("postgres"))
	case "mysql":
		writeDDL = "CREATE TABLE IF NOT EXISTS writes (id BIGINT AUTO_INCREMENT PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)"
		insertWrite = "INSERT INTO writes (ts, payload) VALUES (?, ?)"
		writeReturning = false
		db, err = sql.Open("mysql", buildDSN("mysql"))
	default:
		return fmt.Errorf("DB_ENGINE must be sqlite|postgres|mysql|none, got %q", forcedEngine)
	}
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(pool)
	db.SetMaxIdleConns(pool)
	db.SetConnMaxLifetime(30 * time.Minute)
	return db.Ping()
}

// buildDSN returns DB_DSN if set, else assembles one from discrete env vars so
// every stack in the suite can share the same compose env.
func buildDSN(engine string) string {
	if dsn := os.Getenv("DB_DSN"); dsn != "" {
		return dsn
	}
	host := envOr("DB_HOST", "db")
	user := envOr("DB_USER", "bench")
	pass := envOr("DB_PASS", "bench")
	name := envOr("DB_NAME", "bench")
	switch engine {
	case "mysql":
		port := envOr("DB_PORT", "3306")
		return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true", user, pass, host, port, name)
	case "postgres":
		port := envOr("DB_PORT", "5432")
		return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", user, pass, host, port, name)
	}
	return ""
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func seed() error {
	if _, err := db.Exec(tableSQL); err != nil {
		return err
	}
	if _, err := db.Exec(writeDDL); err != nil {
		return err
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM items").Scan(&n); err != nil {
		return err
	}
	if n >= rows {
		return nil
	}
	if _, err := db.Exec("DELETE FROM items"); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(fmt.Sprintf("INSERT INTO items (id, name, payload) VALUES (%s, %s, %s)",
		placeholders[0], placeholders[1], placeholders[2]))
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	payload := strings.Repeat("abcdefghij", 20) // 200 chars
	for i := 1; i <= rows; i++ {
		if _, err := stmt.Exec(i, fmt.Sprintf("item-%d", i), payload); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
