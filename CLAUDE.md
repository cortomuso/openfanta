# OpenFanta
OpenFanta is a fantacalcio backend: it hosts leagues and provides voti and fantavoti to any client over a REST API. Go, Postgres, one binary. AGPL-3.0.

## Commands

Run everything inside `nix develop` (or direnv). The devshell pins Go, Postgres, sqlc,
oapi-codegen, golangci-lint and gitleaks.

```sh
make test       # unit tests; database tests skip without OPENFANTA_TEST_DATABASE_URL
make test-all   # every test, against a throwaway Postgres on port 5433 in .pgdata/
make test-core  # pure core packages, fails under 95% coverage
make lint       # gofmt check + golangci-lint
make gen        # after changing SQL (sqlc) or api/openapi.yaml (oapi-codegen)
make secrets    # gitleaks over the full history
make vuln       # govulncheck: known vulnerabilities the code can reach
make docs-dev   # documentation site (Astro Starlight in website/)
```

Before calling work done: `make test-all` and `make lint` pass, plus `make test-core` when a pure package changed. CI (`.github/workflows/go.yml`) runs the same steps in the same devshell, plus a check that `make gen` leaves no diff.

## Architecture

- `internal/domain`, `settings`, `timeline`, `engine`, `realmatch` are **pure**: no I/O, no
  clock, no randomness. They hold the scoring rules and their tests are the executable spec.
  Keep them that way and keep the coverage gate.
- `internal/provider` is the provider contract; `provider/sportmonks` is the only implementation,
  `provider/httpx` the resilient HTTP client. Provider shapes never leak past `MatchFacts`.
- `internal/ingest`: fetch → store raw → parse → compute → record. `recompute --reparse`
  re-runs from stored raw payloads without the network.
- `internal/store`: Postgres. Migrations in `migrations/` (numbered `000NN_name.sql`), queries
  in `queries/`, generated sqlc code in `db/`.
- `internal/api`: spec-first. `api/openapi.yaml` is the contract; edit it first, then `make gen`,
  then the handlers. Generated `internal/api/gen.go` and `internal/store/db` are committed.
- `internal/config`: env only (`OPENFANTA_*`, see `.env.example`).

## Invariants

- All points are **integer hundredths** (`domain.Points`). No floats in scoring.
- Raw payloads are append-only; every computation is a versioned, hashed run. Never overwrite
  results. Bump the parser or model version when its output changes.
- League rules are data (`internal/settings/classic.json`, schema in `settings/schema`), not code.
- Scoring is deterministic: same inputs, same output, byte for byte.

## Data and secrets

- Tests never touch the network. Provider fixtures in `internal/provider/sportmonks/testdata/`
  are synthetic; read its README. Regenerate the golden file with
  `go test ./internal/provider/sportmonks -update`.
- **Never commit real Sportmonks responses** (their data, not ours). When real data shows a new
  shape, reproduce it in the fixtures with invented IDs and names.
- **Never commit a token or `.env`.** Sportmonks tokens have no prefix, so `.gitleaks.toml` has a
  custom rule. The token lives in `.env` as `OPENFANTA_SPORTMONKS_TOKEN`.
- Checking against the live API is welcome and has caught real bugs; do it locally, keep the
  responses in your own `raw_payloads` table, and say in the PR what was checked live.

## Workflow

- Work and open questions are GitHub issues grouped in milestones (`gh issue list`). A question
  that comes up while working becomes an issue, never a note in a file.
- Decisions live in code: types, names and tests carry them. No design notes or decision logs.
- Keep comments and text files (`.md`, PR bodies) to the bare minimum. Comment only what the
  code can't say.
- Branches: `m<milestone>/<issue>-<slug>`, e.g. `m1/149-season-stats`.
- Commits: conventional-commit prefix (`feat`, `fix`, `refactor`, `test`, `docs`, `ci`, `build`,
  `chore`, optional scope), then a sentence saying what changed, issue number at the end:
  `feat(api): player season statistics, stats on the players list and sorting by average (#149)`.
- When something can't be verified (e.g. no live data yet), open an issue for it in the same
  milestone instead of leaving it implicit.

## Knowledge graph

`graphify-out/` is local and gitignored; build it with `graphify update .` from the devshell
(AST-only, no API cost). Use the devshell's graphify: `flake.nix` wraps it with
`PYTHONHASHSEED=0`, without which the nixpkgs build crashes on `update`. Without a graph, the
rules below don't apply.

## graphify

This project has a knowledge graph at graphify-out/ with god nodes, community structure, and cross-file relationships.

Rules:
- When graphify-out/graph.json exists, run `graphify query "<question>"` before your first grep, search or source-file read for a codebase question, and put this rule in every subagent prompt that explores code. Read raw files only for lines the graph or an earlier read already located. Use `graphify path "<A>" "<B>"` for relationships and `graphify explain "<concept>"` for focused concepts. These return a scoped subgraph, usually much smaller than GRAPH_REPORT.md or raw grep output.
- If graphify-out/wiki/index.md exists, use it for broad navigation instead of raw source browsing.
- Read graphify-out/GRAPH_REPORT.md only for broad architecture review or when query/path/explain do not surface enough context.
- After modifying code, run `graphify update .` to keep the graph current (AST-only, no API cost).
- A committed graphify-out/graph.json is rewritten whole on every build, so a large diff to it in a pull request is expected. Do not flag it as churn or suggest skipping the graph rebuild or its hooks.
