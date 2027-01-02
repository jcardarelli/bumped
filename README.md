# Bumped

Bumped is a private, local-first restaurant tracker: keep a "want to try" list,
log every visit with your own score, notes, and what you ordered, and find a
place to eat. Details like Michelin stars, chefs, menus, and hours are optional
reference fields: fill in what you know, leave the rest empty.

Built with Go (standard-library `net/http`) on top of SQLite (pure Go, no CGO), with no accounts and no
external services — just a single binary and one database file you own.

## Stack
* Standard-library `net/http` (`http.ServeMux`) for routing
* SQLite via `modernc.org/sqlite` (pure Go, CGO not required)

## Local Development (Go)

### Prerequisites
* Go 1.27+ (no CGO or C compiler required)

### Run
Set `DB` to the SQLite file path (the database file and `restaurants` table are created automatically on startup):

macOS / Linux:
```sh
DB=/tmp/bumped.db go run ./apps/api/cmd/bumped
```

Windows (PowerShell):
```powershell
$env:DB = "$env:TEMP\bumped.db"
go run ./apps/api/cmd/bumped
```

The server listens on `http://localhost:8083` (`/` redirects to the restaurant list; `/ping` returns `pong`).

### Build
```sh
go build -o bumped ./apps/api/cmd/bumped
DB=/tmp/bumped.db ./bumped
```
HTML templates are embedded in the binary (`go:embed`), so it can be run from any directory.

### Test
```sh
go test ./...
go vet ./...
```

### CLI
A companion command-line tool (`apps/cli/cmd/bumped-cli`) manages the same SQLite database without running the web server:
```sh
go build -o bumped-cli ./apps/cli/cmd/bumped-cli

bumped-cli --db /tmp/bumped.db create --name "Joe's Pizza" --address "123 Main St" --chef Joe --stars 3
bumped-cli --db /tmp/bumped.db list [--state NY]
bumped-cli --db /tmp/bumped.db show 1
bumped-cli --db /tmp/bumped.db update 1 --stars 2 --info "visit log"
bumped-cli --db /tmp/bumped.db delete 1   # prompts for confirmation; --force skips it
bumped-cli --db /tmp/bumped.db ingest 1 --file bundle.json   # photos/reviews/metadata bundle; idempotent per source
```
The `ingest` command applies a JSON manifest (same shape as `POST /api/v1/restaurant/{id}/collected-data`) in one transaction and prints per-kind counts (`--json` for the raw summary). Re-running a manifest converges instead of duplicating rows.
The database comes from `--db`, falling back to the `DB` environment variable; pending migrations run automatically, so the CLI works against databases created by older versions. Every command accepts `--json` for script-friendly output, and `create`/`update` accept `--staff`, `--photos`, and `--menus` as comma-separated lists. Only fields you pass to `update` are changed.

## Search & embeddings

`GET /api/v1/restaurants/search?q=<terms>` runs BM25-ranked full-text search over name, chef, address, state, info, hours, staff, photos, and menus using SQLite FTS5 — no configuration required. The index lives in the same database file and is kept in sync automatically for writes from the server or the CLI.

Semantic search is optional and off by default. Set an embedding provider to enable cosine-similarity recall and hybrid results (keyword + semantic fused with Reciprocal Rank Fusion):

```sh
# OpenAI (or any OpenAI-compatible embeddings endpoint)
EMBED_PROVIDER=openai OPENAI_API_KEY=sk-... DB=/tmp/bumped.db ./bumped

# Local Ollama (fully local-first)
EMBED_PROVIDER=ollama EMBED_MODEL=nomic-embed-text DB=/tmp/bumped.db ./bumped
```

| Variable | Purpose |
| --- | --- |
| `EMBED_PROVIDER` | `openai` or `ollama`; unset disables semantic search entirely |
| `EMBED_MODEL` | Model override (`text-embedding-3-small` / `nomic-embed-text` defaults) |
| `EMBED_BASE_URL` | API host override (OpenAI-compatible gateway or Ollama server) |
| `OPENAI_API_KEY` | Required when `EMBED_PROVIDER=openai` |

Vectors are stored in the same SQLite file as packed float32 blobs alongside their model name. New and updated rows are embedded in the background; at startup the server backfills rows that are missing an embedding or were embedded by an older model. When no provider is configured — or the provider is unreachable — search degrades gracefully to keyword-only results. Pick a strategy per request with `?mode=keyword|semantic|hybrid` (default `hybrid`).

## Container
Build the multi-arch (`linux/amd64` + `linux/arm64`) container image with Bazel and load it into Docker:
```sh
bazel run //apps/api/cmd/bumped:image_load
docker run -p 8083:8083 -v bumped-data:/data -e DB=/data/restaurants.db --rm bumped:latest
```
Image settings live in `MODULE.bazel` (base image digest) and `apps/api/cmd/bumped/BUILD.bazel`. On Windows, run Bazel through WSL (see `AGENTS.md`).

## API

The API is documented as an [OpenAPI 3.0 specification](openapi.yaml) — endpoints, request bodies (JSON or form), and error responses. Load it in any OpenAPI tool (Swagger Editor, Postman, `redocly preview-docs openapi.yaml`) for interactive docs. CI keeps the spec honest: a Go test fails when the router and the spec drift apart, and Spectral lints the document on every change.

## Contributing and security

See [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md) for local setup, testing, and pull request guidelines. Report security vulnerabilities privately as described in [.github/SECURITY.md](.github/SECURITY.md).
