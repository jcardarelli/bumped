# Bumped

Go 1.27 API (standard-library `net/http`) backed by SQLite via `modernc.org/sqlite` (pure Go, no CGO required).

## Repository Layout (monorepo)

This repo hosts more than one codebase; keep them cleanly separated so toolchains never bleed into each other:

- **`apps/api`**: the Go API server (`apps/api/cmd/bumped` entry point plus app-private `apps/api/internal/server`).
- **`apps/cli`**: the `bumped-cli` command.
- **`libs/`**: Go packages shared across apps — `store` (model + SQLite access + migration bootstrap), `embed`, `media`, and `migrations` (goose files, embedded). One module rooted at `go.mod` covers all of it.
- **`services/`**: future non-Go services, one directory per service with its own manifests (see `services/README.md`). New polyglot code goes here, never under the root Go module.
- **Root `package.json`**: CI tooling only (semantic-release, Danger, and the Spectral CLI the CI contract-lint step runs) — do not add application dependencies to it. Installed with **pnpm** (version pinned via `packageManager`; use `pnpm install`, `pnpm exec <bin>`).
- **Contracts**: `openapi.yaml` at the root is the single cross-service interface. Services integrate over HTTP against the spec (generating typed clients where their ecosystem calls for it), never by importing another service's source across language boundaries.
- **CI**: one required workflow, `.github/workflows/ci.yml` (job `bazel`), runs `bazel test //...` (Go tests + helm chart checks) plus a native Spectral contract-lint step and the govulncheck hygiene step (on a setup-go toolchain whose version is parsed from the `go_sdk` pin in MODULE.bazel, never hardcoded); the gofmt check rides inside `bazel test //...` as `//bazel/toolchain:toolchain_test` over the repo-wide `//:go_sources` filegroup; docs-only changes still report the check because Bazel serves unchanged inputs from cache. Only the PR-hygiene workflows (Danger, semantic PR lint) and the release workflow sit beside it.

The layout is Bazel-shaped: every app and every shared library is a self-contained directory (a BUILD/package boundary), contracts stay at the root, and cross-language integration remains contract-only.

## Bazel

Bazel (via bazelisk, version pinned in `.bazelversion`) is the single build/test entry point; `bazel test //...` is what CI runs as the one required check. Support files live under `bazel/` (the gazelle target, the contract filegroup, pinned-toolchain BUILD files); only the files Bazel mandates at the workspace root (`.bazelrc`, `.bazelversion`, `.bazelignore`, `MODULE.bazel` + lock) plus the root `BUILD.bazel` (contract-file exports) stay put.

- **Go**: `rules_go` + `gazelle`. BUILD files under `apps/` and `libs/` are generated — run `bazel run //bazel:gazelle` after adding/moving Go code or editing imports (CI fails on drift). Gazelle preserves hand-added attributes inside generated rules (e.g. the `data = [...]` attachments that feed `openapi.yaml` and the goose migration dir to tests that locate them by relative walk); re-run the generator and check the diff after any such edit. Every Go target is additionally vetted at build time by the `tools_nogo` analyzer bundle registered through the `go_sdk.nogo` tag in `MODULE.bazel` — that replaced the former native `go vet ./...` CI step, so do not re-add one.
- **Contract lint**: the OpenAPI spec is linted by a native CI step (Spectral CLI pinned in the root `package.json`), not by Bazel — no node/pnpm toolchain is registered in MODULE.bazel, so keep it that way unless a real Bazel-hosted JS workload appears.
- **Helm chart checks**: the one remaining shell test, `helm/bazel/chart_checks.sh`, over the pinned linux-x64 helm archive in `MODULE.bazel`. Bump URL + checksum together. A partial Bazel-native option exists — `masorange_rules_helm` (BCR, `helm_lint_test` covers the lint half but has no chart-render/template rule, so the script would shrink rather than disappear); adoption is deferred until OCI chart publishing or chart growth makes it pay off — see `docs/ci-bazel-performance.md` (L4) for the full evaluation.
- **Local runs on Windows must go through WSL**: the helm archive is linux-x64, and the Go race detector needs a C toolchain (`build-essential`). Native `go`/`pnpm` workflows still work for quick inner-loop iteration.
- **Test cwd**: shell tests do not get a reliable starting directory — anchor on `${TEST_SRCDIR}/${TEST_WORKSPACE}/<pkg>` like the checked-in scripts do.
- **CI analysis cache**: The CI workflow generates a `buildbuddy.bazelrc` that includes `build --@rules_go//go/config:race` (in addition to `.bazelrc`'s `test`-scoped variant). This makes the race flag consistent across the gazelle binary build (on cache miss) and the test invocation, so the Skyframe analysis cache survives between steps instead of being discarded. The drift gate now runs a cached, pre-built `@gazelle//cmd/gazelle` executable (`/tmp/gazelle-cache/gazelle`, invoked as `update -bzlmod -repo_config /tmp/gazelle-cache/WORKSPACE`) instead of `bazel run //bazel:gazelle`, eliminating the ~54s Skyframe analysis overhead entirely on cache hits; the generated repo_config is cached alongside the binary, keyed on the module inputs. Gazelle is a prebuilt external tool, so the extra flag adds no compile-time cost. If you remove or restructure the generated rc, make sure the race flag stays consistent across all CI commands or you'll pay the analysis cost twice. There is no remote execution: the BuildBuddy worker image is incompatible with runner-built artifacts in both directions — remote links fail on the missing `libresolv` (`undefined reference to res_search`), and remotely executed test binaries fail at startup because the workers' glibc is older than the runners' (`GLIBC_2.32`/`GLIBC_2.34` not found; `--strategy=GoTest` does not cover Bazel's test-execution actions) — and the compile offload measured ~0s at this repo's scale. The remote cache + BES are what help; revisit triggers live in `docs/ci-bazel-performance.md` (D6).

## Project Architecture

- **Main Entry Point**: `apps/api/cmd/bumped/main.go` is the thin entry point that reads `DB`, opens the database, builds the router, and starts the server. Server code lives in `apps/api/internal/server` (`package server`).
- **Routing**: Routes are declared once in the route table in `apps/api/internal/server/router.go` (`restaurantHandler.routes`) and registered by `NewRouter(restaurantStore)`; `main()`, the tests, and the OpenAPI sync test all consume that single table (stdlib `ServeMux` cannot enumerate registered routes).
- **Shared Data Layer**: `libs/store` owns the `Restaurant` model, the SQLite queries, row scanning, list-field encoding, and migration bootstrapping (`store.Open`). Both `apps/api/internal/server` (HTTP) and `apps/cli/cmd/bumped-cli` consume it; schema- and query-level changes belong there once, never duplicated in a handler or command.
- **Templates**: HTML templates are located in `apps/api/internal/server/templates/` and embedded into the binary via `go:embed` (`templateFiles` in `apps/api/internal/server/templates.go`), so the binary does not depend on the working directory.
- **Database**: Uses SQLite. The database file path must be provided via the `DB` environment variable. Schema migrations are managed with [goose](https://github.com/pressly/goose) and embedded in the binary (`libs/migrations/`).

## Data Model & Schema

### `Restaurant` Struct
The `Restaurant` struct lives in `libs/store` (`store.Restaurant`); its JSON tags feed both API responses and `bumped-cli --json` output.

All `Restaurant` fields are persisted to SQLite:
- **Scalar fields**: `id`, `name`, `stars`, `address`, `chef`, `state`, `website`, `info`, `hours`.
- **List fields** (`staff`, `photos`, `menus`): stored as JSON-encoded `TEXT` columns and decoded in `scanRestaurant`.
- **Note**: When adding new fields to the `Restaurant` struct, you **MUST** also add a goose migration in `libs/migrations/` and update the column list, scanner, INSERT, and UPDATE in `libs/store/store.go` — that is now the single place both the API and CLI read from. Follow the `bumped-db` skill (`.agents/skills/bumped-db/SKILL.md`, also invocable as `/skill:bumped-db`) for the full field-change checklist.

### SQLite Schema
Migrations run automatically on startup. The base `restaurants` table is created by `libs/migrations/00001_create_restaurants.sql`, and `libs/migrations/00002_ensure_restaurant_detail_columns.go` backfills `hours`, `staff`, `photos`, and `menus` on databases created before goose.

**Note**: on pre-goose databases that already had the four detail columns, those columns stay nullable (SQLite cannot tighten constraints in place) and their `NULL` values are backfilled to `''`; databases missing them get `NOT NULL DEFAULT ''` columns. Always write all columns explicitly, as the `INSERT` in `apps/api/internal/server/handlers.go` does.
```sql
CREATE TABLE IF NOT EXISTS restaurants (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    stars INTEGER NOT NULL,
    address TEXT NOT NULL,
    chef TEXT NOT NULL,
    state TEXT NOT NULL,
    website TEXT NOT NULL,
    info TEXT NOT NULL,
    hours TEXT NOT NULL DEFAULT '',
    staff TEXT NOT NULL DEFAULT '',
    photos TEXT NOT NULL DEFAULT '',
    menus TEXT NOT NULL DEFAULT ''
);
```

## Collected Restaurant Data

- **Tables**: `restaurant_photos`, `restaurant_reviews`, and `restaurant_metadata` (migration `00005`) hold data agents/operators collect per restaurant. All queries live in `libs/store/items.go`; deleting a restaurant removes its rows and stored photo files explicitly in one transaction (SQLite does not enforce the FK clauses unless the pragma is enabled).
- **Photos are first-class**: rows carry a source `url` plus an optional generated `path` for Bumped's own copy. File bytes never go in SQLite; they live under `MEDIA_DIR` (env var, unset = url-only mode) via `libs/media`. `GET /api/v1/photo/{id}/image` serves local bytes when present and otherwise redirects to the source URL, giving web and image-capable terminal frontends one stable origin. URL-only photos kick off a best-effort background download (same pattern as embeddings).
- **Legacy `photos` column**: migration `00006` backfilled existing `restaurants.photos` JSON URLs into `restaurant_photos` (source `legacy`). The column remains part of the Restaurant API contract, but the detail page renders only the typed rows; new ingestion should use the photos API.
- **Coverage & gaps**: `GET /api/v1/restaurant/{id}/coverage` reports per-kind counts and last-collected timestamps (`store.Coverage`, which returns `ErrNotFound` for an unknown restaurant in the same anchored query); `GET /api/v1/restaurants/gaps?kind=photos|reviews|metadata&limit=` ranks restaurants emptiest-first (count, then stalest, then id) as the collection work queue (`store.Gaps`). Metadata's last-collected time is `MAX(updated_at)` (migration `00009`; `store.upsertMetadata` sets it explicitly because SQLite cannot `ADD COLUMN` with a `CURRENT_TIMESTAMP` default), so re-upserting existing keys counts as collecting again and rotates a restaurant off the head of the metadata gaps ranking.

## Search & Embeddings

- **Keyword search**: an FTS5 external-content index (`restaurant_search`, migration `00003`) over the `search_text` column. `store.Create`/`Update` maintain `search_text` via `searchDoc`; SQL triggers mirror it into the index, so writes from the server *and* the CLI stay searchable. When FTS5 recalls nothing, `store.Search` falls back to a LIKE substring scan over `search_text` (escaped wildcards, name-hits ranked first) so partial terms still match. Migration `00003` backfills legacy rows **before** creating the triggers and bulk-loads the index — that ordering is load-bearing (firing the update trigger's `'delete'` command for never-indexed row ids corrupts the database); see the comment in the migration.
- **Semantic search**: `libs/embed` provides the providers (OpenAI-compatible HTTP, Ollama; configured via `EMBED_PROVIDER`/`EMBED_MODEL`/`EMBED_BASE_URL`/`OPENAI_API_KEY`, unset = disabled) plus float32 pack/unpack and cosine helpers. Migration `00004` adds machine-managed `embedding`/`embedding_model` columns — deliberately **not** part of the `Restaurant` struct or the API contract.
- **Search pipeline**: `store.SearchRanked(ctx, query, mode, limit)` implements keyword/semantic/hybrid modes; hybrid fuses both recalls with Reciprocal Rank Fusion (k=60) and degrades to keyword-only when no embedder is configured or embedding fails. `apps/api/cmd/bumped/main.go` wires the embedder and runs `BackfillEmbeddings` at startup; create/update enqueue best-effort background re-embeds.
- Changing what `searchDoc` indexes does not retroactively update existing rows: they keep their old `search_text` (and embedding) until touched or re-backfilled.

## API Conventions

**OpenAPI**: every route and contract must stay documented in `openapi.yaml` at the repository root. `go test ./...` verifies router/spec synchronization (`TestOpenAPISpecMatchesRoutes` in `apps/api/internal/server/openapi_test.go`), and a CI step lints the document with Spectral (CLI pinned in the root `package.json`).

### Input Methods
**IMPORTANT**: Mutation endpoints accept **Form Data** and **JSON**. Form handling supports both plain names (`name`, `stars`, ...) and legacy `update*` prefixes; JSON uses the plain field names.

- **POST `/api/v1/restaurant/create`**: Accepts form fields or JSON: `name`, `stars` (integer 0–3), `address`, `chef` (required), plus optional `state`, `website`, `info`, `hours`, `staff`, `photos`, `menus`. Returns `201` with the created `Restaurant` JSON.
- **PATCH `/api/v1/restaurant/update/:id`**: Performs a partial update using the URL `:id` parameter (`updateId` is ignored). Accepts the same fields as create or legacy `update*` form fields (`updateName`, etc.). Returns `200` with the full updated `Restaurant` JSON, or a table-row HTML fragment when `HX-Request: true`.
- **DELETE `/api/v1/restaurant/delete/:id`**: Uses the URL parameter `:id` via `c.Param("id")`. Returns an empty `200` for `HX-Request: true` and `apps/api/internal/server/templates/deleted.tmpl` otherwise.

### Output Methods
- **GET `/api/v1/restaurants`, `/api/v1/restaurants/search`, and `/api/v1/restaurant/:id`** return HTML pages by default, or JSON (array of `Restaurant` / single `Restaurant`) when the `Accept` header lists `application/json` without `text/html` — see `wantsJSON` in `apps/api/internal/server/response.go`; clients should send `Accept: application/json` explicitly. `/` redirects to the list and `/ping` returns `"pong"` for health checks.
- **POST create** returns JSON. **PATCH update** returns JSON, or a `<tr>` fragment when `HX-Request: true`. **DELETE** returns a small HTML snippet (or empty `200` for htmx).

## Development Commands

- **Format**: `gofmt -w <files>`
- **Test**: `go test ./...` (quick inner loop) or `bazel test //...` (what CI runs; Go tests run with `-race` via `.bazelrc`)
- **Vet**: `go vet ./...`
- **Build**: `go build -o bumped ./apps/api/cmd/bumped` or `bazel build //apps/api/cmd/bumped`
- **Run**: `DB=/tmp/bumped.db go run ./apps/api/cmd/bumped` (templates are embedded, so working directory is flexible)
- **BUILD files**: `bazel run //bazel:gazelle` regenerates them; never hand-edit generated rules (see the Bazel section for the preserved-attribute exception)

## Conventions & Best Practices

- **Commits**: Make one commit per fix (or logical change); do not bundle unrelated fixes into a single commit.
- **Pull Requests**: Always use the repository's pull request template (`.github/pull_request_template.md`) for any new GitHub PR. When using the GitHub CLI, pass `-T .github/pull_request_template.md` to `gh pr create` and fill in every section of the body before submitting.
- **Template sections are narrative, not forms.** The template's sub-bullets and HTML comments guide *what to think about*, not what to mechanically fill. Answer each section in natural prose (one or more long lines per thought). A single coherent paragraph under `## Product` that covers the intent reads better than stubs for every sub-bullet.
- **No product changes: Product is one line.** If a PR has no product, API, or user-visible effect (CI, build tooling, docs, internal refactors), the Product section is just: "There are no product changes." Do not expand the template's Product sub-prompts (who asked, what users will notice, out of scope, success metric) into process narration. If there are product changes, reference those sub-prompts as guidelines and answer them in natural prose covering what actually matters (who it's for, what users will notice, scope, how we'll know) — not verbatim, bullet-by-bullet form-filling. The template is a guideline, not a form to complete; the same applies to any other section that genuinely doesn't apply: one plain statement, not filler.
- **Dependencies**: Managed with `go.mod` and `go.sum` only — the repository does **not** use a `vendor/` directory. Run `go mod tidy` after changing dependencies and use `-mod=readonly` for reproducible builds.
- **Database Placeholders**: Use `?` for SQLite parameter placeholders in SQL queries.
- **Error Handling**: 
    - Use `log.Println` for request-level errors to avoid crashing the server.
    - Avoid `log.Fatal` or `panic` inside HTTP handlers unless you intend to shut down the entire application.
- **Deployment**: The server listens on `0.0.0.0:8083`. Health check route: `/ping`. Container images are built with Bazel `rules_oci` (multi-arch `//apps/api/cmd/bumped:image_tarball` index; the shipped `race=false` + `pure` binary config is enforced by the `bazel/oci.bzl` transition on both the index and single-arch legs, and CI docker-smoke-tests it; `ko`/`.ko.yaml` removed — see D11/D13 in `docs/ci-bazel-performance.md`); pass `DB` at runtime.
- **Shell Scripts**: Always follow the [Google shell style guide](https://google.github.io/styleguide/shellguide.html): `#!/bin/bash`, two-space indent, `"${var}"` expansions, `[[ ]]` tests, `$(...)` substitution, errors to stderr. Exception: skip the guide's verbose function-header comment blocks (Description/Globals/Arguments/Outputs/Returns) — keep function comments brief.
