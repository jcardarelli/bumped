# Bumped

Go 1.27 Gin API backed by SQLite via `modernc.org/sqlite` (pure Go, no CGO required).

## Project Architecture

- **Main Entry Point**: `main.go` contains the server initialization, database migrations, and routing.
- **Routing**: Routes are defined in `newRouter(database)` in `router.go`, shared by `main()` and tests.
- **Templates**: HTML templates are located in `templates/` and embedded into the binary via `go:embed` (`templateFiles` in `main.go`), so the binary does not depend on the working directory.
- **Database**: Uses SQLite. The database file path must be provided via the `DB` environment variable. Schema migrations are managed with [goose](https://github.com/pressly/goose) and embedded in the binary (`migrations/`).

## Data Model & Schema

### `Restaurant` Struct
All `Restaurant` fields are persisted to SQLite:
- **Scalar fields**: `id`, `name`, `stars`, `address`, `chef`, `state`, `website`, `info`, `hours`.
- **List fields** (`staff`, `photos`, `menus`): stored as JSON-encoded `TEXT` columns and decoded in `scanRestaurant`.
- **Note**: When adding new fields to the `Restaurant` struct, you **MUST** also add a goose migration in `migrations/` and update any relevant SQL queries.

### SQLite Schema
Migrations run automatically on startup. The base `restaurants` table is created by `migrations/00001_create_restaurants.sql`, and `migrations/00002_ensure_restaurant_detail_columns.go` backfills `hours`, `staff`, `photos`, and `menus` on databases created before goose.

**Note**: on databases upgraded from pre-goose builds, the four detail columns keep their original nullable definition (SQLite cannot tighten constraints in place); their `NULL` values are backfilled to `''` so data reads identically to a fresh database. Always write all columns explicitly, as the `INSERT` in `main.go` does.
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

## API Conventions

### Input Methods
**IMPORTANT**: Mutation endpoints accept **Form Data** and **JSON**. Form handling supports both plain names (`name`, `stars`, ...) and legacy `update*` prefixes; JSON uses the plain field names.

- **POST `/api/v1/restaurant/create`**: Accepts form fields or JSON: `name`, `stars` (integer 0–3), `address`, `chef` (required), plus optional `state`, `website`, `info`, `hours`, `staff`, `photos`, `menus`. Returns `201` with the created `Restaurant` JSON.
- **PATCH `/api/v1/restaurant/update/:id`**: Performs a partial update using the URL `:id` parameter (`updateId` is ignored). Accepts the same fields as create or legacy `update*` form fields (`updateName`, etc.). Returns `200` with the full updated `Restaurant` JSON, or a table-row HTML fragment when `HX-Request: true`.
- **DELETE `/api/v1/restaurant/delete/:id`**: Uses the URL parameter `:id` via `c.Param("id")`. Returns an empty `200` for `HX-Request: true` and `templates/deleted.tmpl` otherwise.

### Output Methods
- **GET `/api/v1/restaurants` and `/api/v1/restaurant/:id`** return HTML pages; `/` redirects to the list and `/ping` returns `"pong"` for health checks.
- **POST create** returns JSON. **PATCH update** returns JSON, or a `<tr>` fragment when `HX-Request: true`. **DELETE** returns a small HTML snippet (or empty `200` for htmx).

## Development Commands

- **Format**: `gofmt -w <files>`
- **Test**: `go test ./...`
- **Vet**: `go vet ./...`
- **Build**: `go build -o bumped .`
- **Run**: `DB=/tmp/bumped.db go run .` (templates are embedded, so working directory is flexible)

## Conventions & Best Practices

- **Commits**: Make one commit per fix (or logical change); do not bundle unrelated fixes into a single commit.
- **Dependencies**: Managed with `go.mod` and `go.sum` only — the repository does **not** use a `vendor/` directory. Run `go mod tidy` after changing dependencies and use `-mod=readonly` for reproducible builds.
- **Database Placeholders**: Use `?` for SQLite parameter placeholders in SQL queries.
- **Error Handling**: 
    - Use `log.Println` for request-level errors to avoid crashing the server.
    - Avoid `log.Fatal` or `panic` inside HTTP handlers unless you intend to shut down the entire application.
- **Deployment**: The server listens on `0.0.0.0:8083`. Health check route: `/ping`. Container images are built with `ko` (`.ko.yaml`); pass `DB` and `GIN_MODE=release` at runtime.