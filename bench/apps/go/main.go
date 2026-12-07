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
)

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

	mux := http.NewServeMux()
	mux.HandleFunc("/hello", handleHello)
	mux.HandleFunc("/db", handleDB)
	mux.HandleFunc("/write", handleWrite)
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
		rowGet("/hello?work=0", "JSON only · pure HTTP floor")
	count := "03"

	if forcedEngine != "none" {
		slug, label := dbIcon(forcedEngine)
		if slug != "" {
			icons += `<span class="plus">+</span>` + iconSpan(slug, label)
			facts += fact("database", label)
		}
		facts += fact("seeded rows", "10,000")
		rows += rowGet(fmt.Sprintf("/db?id=%d", randomItemID()), "read one row from items") +
			rowPost("/write", "insert one durable row")
		count = "05"
	}

	facts += `<div class="fact"><span class="k">status</span><span class="v ready">ready</span></div>` +
		`<div class="fact"><span class="k">docs</span><span class="v"><a href="https://litebenchy.e4dx.com" target="_blank" rel="noreferrer">litebenchy.e4dx.com ↗</a></span></div>`
	rows += rowGet("/health", "readiness check")

	page := homeHTML
	page = strings.ReplaceAll(page, "{{ICONS}}", icons)
	page = strings.ReplaceAll(page, "{{FACTS}}", facts)
	page = strings.ReplaceAll(page, "{{ROWS}}", rows)
	page = strings.ReplaceAll(page, "{{COUNT}}", count)
	return page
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
	pool := 10
	if s := os.Getenv("DB_POOL"); s != "" {
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			pool = v
		}
	}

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
