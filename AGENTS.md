# Bumped

Go 1.25 Gin API backed by SQLite via modernc.org/sqlite (pure Go, no CGO required locally).

## Commands

- Format edited files: `gofmt -w <files>`
- Test: `go test ./...`
- Vet: `go vet ./...`
- Build: `go build -o bumped .`
- Run: `DB=/tmp/bumped.db go run .` (from repo root so `templates/*.tmpl` loads)
- Server listens on `0.0.0.0:8083`; `DB` must be set to a non-empty path.

## Conventions

- Dependencies are vendored in `vendor/`; do not hand-edit vendor files.
- Prefer `go run .` / `go build .` over single-file commands as the package grows.
- Handlers currently read form fields (`c.PostForm`), despite some older scripts sending JSON.
- Ignore existing uncommitted changes under `vendor/` unless asked to update dependencies.
