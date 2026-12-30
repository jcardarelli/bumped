---
name: bumped-db
description: End-to-end workflow for adding or changing a field on the Restaurant model in the bumped SQLite schema. Use when adding a struct field, writing a goose migration, or touching restaurantColumns, scanRestaurant, or the restaurant INSERT/UPDATE statements.
---

# Bumped DB field changes

Every persisted `Restaurant` field must appear in all seven places below. A field that exists in the struct but not in the schema or queries silently breaks reads or writes.

## Checklist: scalar field (example: `phone`)

Work top to bottom; each step names the file that owns it.

1. **Struct + scan** — `apps/api/internal/server/restaurant.go`
   - Add `Phone string` with a `json:"phone"` tag to `Restaurant`.
   - Append `phone` to the `restaurantColumns` constant; the `scanner.Scan(...)` argument order in `scanRestaurant` must match that list exactly.
2. **Migration** — `libs/migrations/`
   - Run `scripts/new_migration.sh add_phone_column` (relative to this skill directory) to scaffold the next sequential goose file. It follows the repo's shell style convention (Google shell style; see **Shell Scripts** in `AGENTS.md`) — match it if you extend the script.
   - Up: `ALTER TABLE restaurants ADD COLUMN phone TEXT NOT NULL DEFAULT '';`
   - Down: `ALTER TABLE restaurants DROP COLUMN phone;`
   - New `*.sql` files are embedded automatically (`//go:embed *.sql` in `libs/migrations/embed.go`); no registration step. For conditional or backfill logic, follow the Go-migration pattern of `00002_ensure_restaurant_detail_columns.go` instead.
3. **Request parsing** — `apps/api/internal/server/request.go`
   - Add `Phone *string` to both `restaurantFields` and `jsonRestaurantFields` (JSON tag `phone`).
   - Form path: `Phone: firstPostForm(c, "phone", "updatePhone")`.
   - JSON path: copy `Phone: payload.Phone` into the returned `restaurantFields`.
4. **Handlers** — `apps/api/internal/server/handlers.go`
   - `createRestaurant`: `phone := optionalValue(fields.Phone)` (or `requiredValue` for required fields); add the column, one `?`, and the argument to the INSERT — placeholder count must equal argument count; add `Phone: phone` to the `Restaurant` literal in the 201 response.
   - `updateRestaurant`: add an `if fields.Phone != nil { ... }` block; add the column and `?` to the UPDATE SET clause.
5. **Templates** — `apps/api/internal/server/templates/`
   - `restaurant.tmpl` renders the detail page; add the field where it belongs. Templates are embedded via `go:embed` (`apps/api/internal/server/templates.go`), so no path changes are needed.
6. **Tests** — `apps/api/internal/server/`
   - `migration_test.go`: add the column name to the expected list in `TestFreshDatabaseHasAllColumnsAndMigrationHistory`.
   - `router_test.go`: extend `TestRestaurantCRUD` / `TestCreateJSON` for a create + update round-trip.
7. **Verify**
   - `gofmt -w <changed files> && go vet ./... && go test ./...`

## List fields (`[]string`)

Follow the `staff` / `photos` / `menus` pattern exactly:

- Column: `TEXT NOT NULL DEFAULT ''`; the value is a JSON-encoded array.
- Scan: decode through `sql.NullString` + `json.Unmarshal`, guarded by `!= ""` (see `scanRestaurant`).
- Write: `encodeListField(...)` — stores `''` for empty lists, never `"null"`.
- Update semantics: an absent field preserves the stored list; an explicit empty list clears it (covered by `TestUpdateWithoutListFieldsPreservesStoredLists` and `TestExplicitEmptyListClearsStoredList`).

## SQLite gotchas

- Parameter placeholder is `?`, never `$1`.
- SQLite cannot tighten constraints in place: `ADD COLUMN ... NOT NULL` requires a `DEFAULT`, and pre-existing nullable columns stay nullable (see `00002`).
- `00001` uses `CREATE TABLE IF NOT EXISTS`, so it can never alter an existing database; every change to an existing table goes in a new numbered migration.