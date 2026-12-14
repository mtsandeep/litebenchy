# litebenchy

A single-binary, interactive load-test runner for **any** VPS or deployed web stack. Point it at a URL, it sweeps concurrency (VUs), measures throughput/latency, captures a sample response per step, and writes a self-contained HTML report. Designed to run **as-deployed** (any reverse proxy/TLS/CDN in front is included) so you can compare stacks and boxes on equal footing.

Docs and landing page: <https://litebenchy.e4dx.com>

Source: <https://github.com/mtsandeep/litebenchy>

Benchmark fixture images: <https://hub.docker.com/r/mtsandeep/litebenchy>

- **TUI** for interactive runs, or **scriptable** with flags.
- **HTML report**: at-SLA RPS, break point, per-rep best, charts, per-step samples, methodology, caveats, reproduce command.
- **Auth**: static headers/cookies/basic, and a shared **pre-auth URL** session.
- **Insights**: real-world concurrent-user estimate, configurable think time, configurable sample capture size.

## Repository layout

| Path | Contents |
|---|---|
| `cmd/litebenchy/` | CLI / TUI entrypoint |
| `internal/` | Runner, report renderer, TUI, config, results |
| `bench/` | Benchmark fixture apps and reference composes |
| `docs/` | Benchmark specification |
| `landing/` | Public homepage and docs site |
| `mocks/` | Static design previews (fixture page, report) |
| `scripts/` | Compose generation and fixture-page sync helpers |

---

## Install

Download a prebuilt binary from the [GitHub Releases page](https://github.com/mtsandeep/litebenchy/releases) — **no Go toolchain is needed**.

`k6` is **not bundled**. litebenchy looks for it in this order:

1. `--k6 /path/to/k6`
2. `k6` / `k6.exe` next to the `litebenchy` binary
3. `k6` in a `bin/` folder next to the binary
4. `k6` on `PATH`

If it is missing, the runner exits with the official download link:
<https://github.com/grafana/k6/releases>.

---

## Build from source

PowerShell:

```powershell
go build -o litebenchy.exe ./cmd/litebenchy
```

bash / zsh:

```bash
go build -o litebenchy ./cmd/litebenchy
```

---

## Quick start

### Interactive (TUI)

PowerShell:

```powershell
.\litebenchy.exe
```

bash / zsh:

```bash
./litebenchy
```

k6 is auto-detected. Add `--k6 /path/to/k6` if it is somewhere unusual.

The wizard has three starting points:

| Mode | What it does |
|---|---|
| **Benchmark a URL** | Use an app that is already deployed and reachable. Enter just the URL and a label (blank defaults to the URL host); method, body, and auth are under **Advanced request options**. Save a configured target by name from the run queue and load it next time. |
| **Benchmark on LiteBin** | Use an already installed LiteBin and benchmark on it. Pair this machine or paste an admin token, then choose **Run litebenchy** (quick score), **Run litebenchy (uncapped)** (test until it breaks; run it near the target), or **Advanced** (Table A, Table B, Table C — heavy, every stack × DB, a combined read+write matrix, or a custom stack/DB/mode selection). |
| **New VPS fast lane** | Install LiteBin and benchmark. Shows the non-interactive install command with `--create-admin`, then handles the pairing and suite flow. |

After a successful pairing or token paste, choose **Save token for next time**. Tokens are stored in the per-user config directory (`litebenchy/credentials.json`, user-only permissions where supported), and the connect screen offers **Use saved token** plus **Forget saved token** on later runs.

Saved URL targets live in `litebenchy/targets.json` in the same directory. They store the URL, label, method, body, headers, cookies, basic auth, pre-auth settings, and host overrides; the save screen has an **Include auth values** toggle.

Suite cells are deployed one at a time: deploy → wait for `/health` → warm the test path → measure → write the HTML report → delete the project and volumes. Database suites default to the **combined per database** layout: one container per stack × database, read then write against the same deployment. Pick **Separate read/write cells** on the layout screen when each workload should get a fresh container and volume. Cleanup needs an **admin-scope** token. Pick Smoke, Standard, Full, Heavy (the Table C default), or a custom profile.

When a suite or URL plan has multiple cells or targets, litebenchy also writes a **combined summary report** (`litebenchy-summary-*.html`) with each target's at-SLA RPS, break point, best-rep capacity, elapsed time, total plan time, and links to the per-cell reports. Press `c` on the results screen to open it. The one-click **Run litebenchy** and **Run litebenchy (uncapped)** flows write their own **quick report** (`litebenchy-quick-*.html`) with the score, gates, mode, and links to the phase reports.

Release binaries pin the fixture images to the release tag (`mtsandeep/litebenchy:go-vX.Y.Z`), so a cached older `:go` image cannot be reused silently. Development builds use the floating `:go` tags.

Suite deploys request **unlimited CPU and memory** (`0/0` in LiteBin), so node defaults do not cap a benchmark. Per-stack concurrency, DB pool sizes, and DB server settings are listed in [docs/BENCHMARK-SPEC.md](docs/BENCHMARK-SPEC.md#resource-and-runtime-settings).

These fixtures are a **baseline, not a leaderboard**: same app, work, and DB budget across stacks, with no CPU/memory caps. Real-world performance still depends on framework, queries, caching, payloads, proxy/TLS, and tuning.

**Table C** adds a deliberately heavy `/heavy` workload (fixed SHA-256 CPU chain + 16 KiB payload, calibrated around ~50 ms of CPU per request on a 1 vCPU box) so you can measure how much *real work* a box absorbs. Table C defaults to the **Heavy** profile (`1,2,4,8,16,32,64` VUs) because the workload breaks at low VU counts on a small box; the one-click run auto-scales instead. The Heavy profile is sized for a 1 vCPU box — on a large box, use the one-click run or a custom profile with higher VUs. See [docs/BENCHMARK-SPEC.md](docs/BENCHMARK-SPEC.md#heavy-work-bundle-table-c).

Keys: `↑/↓` move · `enter` select · `space` toggle projects · `d` remove the last queued target · `esc` back · `ctrl+c` quit (during a run: abort and clean up).

During a run it streams each step's RPS / med / p95 / p99 / fail, a running "best so far", a live elapsed clock, and the plan progress. When done it lists each cell's at-SLA RPS, break point, elapsed time, and report path. Select a row with the arrow keys and press `Enter` or `o` to open the full HTML report in your browser.

If you abort with `ctrl+c`, completed cells keep their reports, the combined summary is still written for suite/URL plans, and cells that never ran are listed as **cancelled** (no per-cell report is created).

### Non-interactive

PowerShell:

```powershell
.\litebenchy.exe `
  --url "https://app.example.com/api/items" `
  --cell "go:mysql" `
  --sla 1000 `
  --think 0.2 `
  --real-think 5 `
  --sample-limit 16 `
  --vus "10,25,50,100,200" `
  --duration 10s `
  --reps 3 `
  --out results
```

bash / zsh:

```bash
./litebenchy \
  --url "https://app.example.com/api/items" \
  --cell "go:mysql" \
  --sla 1000 \
  --think 0.2 \
  --real-think 5 \
  --sample-limit 16 \
  --vus "10,25,50,100,200" \
  --duration 10s \
  --reps 3 \
  --out results
```

Prints:

```
cell=go:mysql  at-SLA(p95<=1000ms)=NN.NN rps  break=0 VUs
report: results/litebenchy-go-mysql-YYYYMMDD-HHMMSS.html
```

---

## Flags

| Flag | Default | Description |
|---|---|---|
| `--url` | — | Target URL. Supplying it (or `--yes`) runs non-interactively. |
| `--cell` | `target` | Run label (e.g. `go:mysql`, `php:none`). Used only in the report title/filename. |
| `--sla` | `1000` | Target **p95 in ms**. "At-SLA RPS" = best step whose p95 ≤ SLA and fail < 5%. |
| `--think` | `0.2` | Think time (seconds) each VU sleeps between requests. |
| `--real-think` | `5` | Assumed real-user think time (seconds) for the concurrent-users estimate. |
| `--sample-limit` | `16` | Max response-body size in KB captured per step. `0` = full body (bigger HTML). |
| `--vus` | `10,25,50,100,200` | Comma-separated VU steps. |
| `--duration` | `10s` | Duration of each load step (VU sweep or rate ramp). |
| `--reps` | `3` | Repetitions of the whole sweep. |
| `--auto` | `false` | Auto VUs: double, confirm a failure, then step up from the last pass until the SLA breaks. |
| `--vu-start` | `1` | Auto mode: first VU step; VUs double from here. |
| `--vu-step` | `25` | Auto mode: max refinement resolution (VUs). |
| `--vu-max` | `2000` | Auto mode: hard VU ceiling (safety stop). |
| `--vu-confirm` | `1` | Auto mode: reruns of a failing step before the break is accepted. |
| `--auto-budget` | `1800` | Auto mode: time budget in seconds (safety stop). |
| `--auto-rate` | `false` | Auto rates: ramp arrival rate instead of VUs. |
| `--rate-linear` | `false` | Auto-rate: add `--rate-step` each time instead of doubling (bounded ramps). |
| `--rate-start` | `10` | Auto-rate: first rate in req/s. |
| `--rate-step` | `50` | Auto-rate: step size for linear ramps; max refinement step otherwise (0 disables refinement). |
| `--rate-max` | `5000` | Auto-rate: hard req/s ceiling (safety stop). |
| `--rate` | `0` | Constant arrival rate in req/s (snapshot mode). `0` = fixed VUs. |
| `--pre-vus` | `50` | Arrival-rate preallocated VUs. |
| `--max-vus` | `300` | Arrival-rate max VUs. |
| `--out` | `results` | Output directory for HTML reports. |
| `--k6` | auto | Path to k6. If omitted: next to litebenchy, then `bin/`, then `PATH`. |
| `--yes` | `false` | Run without the TUI (requires `--url`). |
| `--insecure` | `false` | Skip TLS verification (self-signed / private CA). |
| `--host` | — | DNS override `host=ip`. Repeatable. For `*.localhost` or hosts without DNS. |
| `--header` | — | Request header `Name: value`. Repeatable. `$ENV` is expanded. |
| `--cookie` | — | Cookie `name=value`. Repeatable. `$ENV` is expanded. |
| `--basic` | — | Basic auth `user:pass` (becomes `Authorization: Basic …`). |
| `--pre-auth-url` | — | URL hit **once** in k6 `setup()`; its `Set-Cookie` is reused by all VUs. |
| `--pre-auth-method` | `GET` | HTTP method for the pre-auth request. |
| `--pre-auth-body` | — | Request body for the pre-auth request (e.g. a login form). |

---

## Authentication

One shared session is established once and reused by every VU (this is a load test, not a functional test suite).

The examples use bash/zsh. In PowerShell, use `.\litebenchy.exe` and
`$env:VAR = "…"` instead of `export VAR="…"`.

### Bearer token / API key

```bash
export API_TOKEN="…"    # keep secrets in the environment
./litebenchy --url "https://api.example.com/items" \
  --header 'Authorization: Bearer $API_TOKEN'
```

`--header 'X-API-Key: $API_KEY'` works the same way.

### Basic auth

```bash
./litebenchy --url "https://api.example.com/items" --basic "user:pass"
```

### Static cookie

```bash
./litebenchy --url "https://app.example.com/" --cookie "session=abc123"
```

### Pre-auth URL (session / SSO / magic link)

Hit a URL once that establishes a session; litebenchy captures the `Set-Cookie` and every VU reuses it.

```bash
# GET a magic link that sets a session cookie
./litebenchy --url "https://app.example.com/dashboard" \
  --pre-auth-url 'https://app.example.com/auth/magic?token=$MAGIC_TOKEN'

# POST a login form (the response's Set-Cookie is reused)
./litebenchy --url "https://app.example.com/dashboard" \
  --pre-auth-url "https://app.example.com/login" \
  --pre-auth-method POST \
  --pre-auth-body 'user=me&pass=$APP_PASS'
```

### Secret hygiene

- Prefer `$ENV_NAME` in header/cookie/body values; the runner expands them (`os.ExpandEnv`).
- Secrets are **never** written to the report or the reproduce command — only **header/cookie names** and a **redacted** pre-auth URL (query stripped) are shown.

> Planned (not yet): OAuth2 client-credentials token exchange, and CSRF-token form login (`--login-csrf-field`).

---

## Reading the report

- **At-SLA RPS** — headline usable capacity: the best step still inside `p95 ≤ SLA`. If no step qualifies, the report shows the peak observed step and its p95, marked **over SLA**, instead of zero.
- **Break point** - the first VU step (or rate step for a ramp) above the highest passing step that leaves the SLA or shows failures. A transient dip at a lower load is ignored if a higher load recovers and passes; a clean run means the highest tested load passed. Shown as **none** when no step ever passed.
- **Auto mode** - VUs double (`1,2,4,8…`) until a confirmed failure, then step up from the last pass by `min(--vu-step, 10% of the last pass)` until the next step fails. `--auto-rate` does the same with arrival rate (double, then refine by `--rate-step`); `--rate-linear` adds `--rate-step` each time for a bounded 10, 20, 30… ramp. The break is the first confirmed failing step; the report shows the last pass and the break range. A 2 s settle between runs lets the server drain.
- **Per-rep best** — each rep's best step; the winning rep is highlighted (★).
- **Elapsed** — wall-clock time for the plan; each per-cell report shows its warm-up plus measured run time.
- **Charts** — RPS vs load and p95 vs load, one line per rep, best rep bold, SLA line dashed.
- **Sample per step** — an icon on each row opens a fixed, scrollable modal with the captured response body.
- **Concurrent users** — `≈ RPS × (real think time + service time)` at the at-SLA point.
- **Method / caveats / reproduce** — what was run and how to repeat it.

### Litebenchy score (one-click run)

**Run litebenchy** deploys Go + SQLite once and produces a single number, higher is better. There are two modes:

- **Run litebenchy** (local) — the heavy phase doubles VUs (`1,2,4,8…`), reruns a failing step once to confirm, then steps up from the last pass until the next step fails; it stops at the confirmed break or the 30-minute safety cap. The light and DB gates step from **10 to 50 rps in 10 rps increments**. A gate passes if it reaches 50 rps (or the mix-implied rate, when that is lower); the full-mix rate above 50 is marked capped and unverified.
- **Run litebenchy (uncapped)** — the same structure, but every phase uses an **arrival-rate ramp** that keeps going until the server breaks. The heavy phase uses `10, 20, 40…` req/s with `min(50, 10%)` refinement; the light and DB gates also ramp to their break and report the passing capacity against the mix targets. Run it from a machine near the target. If k6 saturates before the server does, the phase is marked **runner-limited** and the result is a lower bound.
- **Score** — estimated concurrent standard users: `heavy RPS × 5 / 0.10 = 50 × heavy RPS`. A box at 48 heavy req/s scores **2,400**.

The score is an estimate under that mix and think time, not a universal user count. The heavy RPS, gate results, mode, and qualified/unqualified/runner-limited verdict are shown next to it in the TUI, the heavy report, and the one-page **quick report** (`results/litebenchy-quick-*.html`, press `c` on the results screen). If the heavy sweep hits the time cap or ceiling without a break, the score is marked as a **lower bound**.

### What the numbers mean (and don't)

- The VU sweeps are **single-endpoint, closed-loop**: each VU sends one request, waits, then sleeps `--think`. The one-click light/DB gates are 10→50 rps arrival-rate steps (local) or ramps to the break (uncapped). RPS is throughput under that pattern, **not a user count**.
- The target URL is hit **as-is**; any reverse proxy/CDN/TLS in front is included (the runner doesn't add or assume one).
- Reads are **warm-cache**; SQLite is in-process while MySQL/Postgres are networked containers.
- Real pages fan out to many endpoints/assets and arrive in bursts, so treat At-SLA RPS as a **capacity ceiling**, not a promise of X users.

---

## Output

```
results/
  litebenchy-<cell>-<timestamp>.html
```

The report is self-contained (inline CSS/JS, no CDN) and has a **Print / Save PDF** button.

---

## How it works

- Generates a k6 script with your VU steps or rate ramp, think time, and auth config.
- `setup()` performs the pre-auth/login once; `default()` reuses the resulting cookies/headers for every VU.
- Captures the first successful response per step (VU 1, iteration 0), base64-logged so it survives escaping, capped by `--sample-limit`.
- Parses k6's summary export and computes at-SLA RPS / break point, then renders the HTML report.
