# Bumped

Bumped is a private, local-first restaurant tracker: keep a "want to try" list,
log every visit with your own score, notes, and what you ordered, and find a
place to eat. Details like Michelin stars, chefs, menus, and hours are optional
reference fields: fill in what you know, leave the rest empty.

Built with Go + Gin on top of SQLite (pure Go, no CGO), with no accounts and no
external services — just a single binary and one database file you own.

## Stack
* Gin Web Framework for routing
* SQLite via `modernc.org/sqlite` (pure Go, CGO not required)

## Local Development (Go)

### Prerequisites
* Go 1.27+ (no CGO or C compiler required)

### Run
Set `DB` to the SQLite file path (the database file and `restaurants` table are created automatically on startup):

macOS / Linux:
```sh
DB=/tmp/bumped.db go run ./cmd/bumped
```

Windows (PowerShell):
```powershell
$env:DB = "$env:TEMP\bumped.db"
go run ./cmd/bumped
```

The server listens on `http://localhost:8083` (`/` redirects to the restaurant list; `/ping` returns `pong`).

### Build
```sh
go build -o bumped ./cmd/bumped
DB=/tmp/bumped.db ./bumped
```
HTML templates are embedded in the binary (`go:embed`), so it can be run from any directory. Set `GIN_MODE=release` to disable Gin's debug output.

### Test
```sh
go test ./...
go vet ./...
```

### CLI
A companion command-line tool (`cmd/bumped-cli`) manages the same SQLite database without running the web server:
```sh
go build -o bumped-cli ./cmd/bumped-cli

bumped-cli --db /tmp/bumped.db create --name "Joe's Pizza" --address "123 Main St" --chef Joe --stars 3
bumped-cli --db /tmp/bumped.db list [--state NY]
bumped-cli --db /tmp/bumped.db show 1
bumped-cli --db /tmp/bumped.db update 1 --stars 2 --info "visit log"
bumped-cli --db /tmp/bumped.db delete 1   # prompts for confirmation; --force skips it
```
The database comes from `--db`, falling back to the `DB` environment variable; pending migrations run automatically, so the CLI works against databases created by older versions. Every command accepts `--json` for script-friendly output, and `create`/`update` accept `--staff`, `--photos`, and `--menus` as comma-separated lists. Only fields you pass to `update` are changed.

## Container (`ko`)
Building container images requires [`ko`](https://ko.build/install/) (`go install github.com/google/ko@latest` or `brew install ko`), or `go run github.com/google/ko@latest`:
```sh
IMAGE=$(ko build --local --base-import-paths ./cmd/bumped)
docker run -p 8083:8083 -v bumped-data:/data -e GIN_MODE=release -e DB=/data/restaurants.db --rm "$IMAGE"
```
Container build settings live in `.ko.yaml`.

## API

The API is documented as an [OpenAPI 3.0 specification](openapi.yaml) — endpoints, request bodies (JSON or form), and error responses. Load it in any OpenAPI tool (Swagger Editor, Postman, `redocly preview-docs openapi.yaml`) for interactive docs. CI keeps the spec honest: a Go test fails when the router and the spec drift apart, and Spectral lints the document on every change.

## Contributing and security

See [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md) for local setup, testing, and pull request guidelines. Report security vulnerabilities privately as described in [.github/SECURITY.md](.github/SECURITY.md).
