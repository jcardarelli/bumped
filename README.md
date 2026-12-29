# Bumped
Golang API for managing restaurant info

## Stack
* Gin Web Framework for routing
* SQLite via `modernc.org/sqlite` (pure Go, CGO not required)

## Container (`ko`)
`ko` is **only** needed to build container images (regular `go build` / `go run` / `go test` only require Go).

Install [`ko`](https://ko.build/install/) (`go install github.com/google/ko@latest` or `brew install ko`), or invoke it directly via `go run github.com/google/ko@latest`:
```
IMAGE=$(ko build --local --base-import-paths .)
docker run -p 8083:8083 -v bumped-data:/data -e GIN_MODE=release -e DB=/data/restaurants.db --rm "$IMAGE"
```
Container build settings live in `.ko.yaml`. Open `http://localhost:8083/` for the restaurant list or `http://localhost:8083/ping` for health checks.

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
