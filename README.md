# Bumped
Golang API for managing restaurant info

## Stack
* Gin Web Framework for routing
* SQLite via `modernc.org/sqlite` (pure Go, CGO not required)

## Docker
```
docker build -t bumped:latest .
docker run -p 8083:8083 -v bumped-data:/data --rm bumped:latest
```
The image sets `DB=/data/restaurants.db` by default. Open `http://localhost:8083/` for the restaurant list or `http://localhost:8083/ping` for health checks.

## Build
```
go build -o bumped .
```

## Run locally
`DB` must point to a SQLite database file, and the binary embeds its HTML templates so it can run from any directory:
```
DB=/tmp/bumped.db go run .
```

## API
* `GET /api/v1/restaurants` — HTML list with inline update/delete controls
* `GET /api/v1/restaurant/:id` — HTML detail page
* `POST /api/v1/restaurant/create` — create; accepts form fields or JSON (`name`, `stars` 0–3, `address`, `chef`, plus optional `state`, `website`, `info`)
* `PATCH /api/v1/restaurant/update/:id` — partial update using URL `:id`; accepts the same fields or legacy `update*` form fields
* `DELETE /api/v1/restaurant/delete/:id` — delete by ID
