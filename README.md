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

## Container (`ko`)
Building container images requires [`ko`](https://ko.build/install/) (`go install github.com/google/ko@latest` or `brew install ko`), or `go run github.com/google/ko@latest`:
```sh
IMAGE=$(ko build --local --base-import-paths ./cmd/bumped)
docker run -p 8083:8083 -v bumped-data:/data -e GIN_MODE=release -e DB=/data/restaurants.db --rm "$IMAGE"
```
Container build settings live in `.ko.yaml`.

## API
* `GET /api/v1/restaurants` — HTML list with inline update/delete controls
* `GET /api/v1/restaurant/:id` — HTML detail page
* `POST /api/v1/restaurant/create` — create; accepts form fields or JSON (`name`, `stars` 0–3, `address`, `chef`, plus optional `state`, `website`, `info`, `hours`, `staff`, `photos`, `menus`; `staff`, `photos`, and `menus` accept repeated form values or JSON arrays)
* `PATCH /api/v1/restaurant/update/:id` — partial update using URL `:id`; accepts the same fields or legacy `update*` form fields
* `DELETE /api/v1/restaurant/delete/:id` — delete by ID

## Contributing and security

See [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md) for local setup, testing, and pull request guidelines. Report security vulnerabilities privately as described in [.github/SECURITY.md](.github/SECURITY.md).
