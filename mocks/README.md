# Design mocks

Static design references — not deployed and not used by the runner.

- `fixture-landing.html` — finalized human-facing page used by the benchmark fixtures. Open with `?db=none` for the no-database variant.
- `report-preview.html` — synthetic all-cases report: 3 reps, break points, failures, auth, sample responses, and expanded detail tables.

The real templates live in:

- `bench/home.html` — fixture home page (run `scripts/sync-home.ps1` after editing)
- `internal/report/report.html` — HTML report
