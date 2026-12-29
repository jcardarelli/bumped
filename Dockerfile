FROM golang:1.27-alpine AS build
WORKDIR /build
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY main.go router.go ./
COPY templates/ ./templates/

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/bumped .

FROM alpine:3.20
RUN adduser -D -H -u 10001 app && mkdir -p /data && chown app:app /data

ENV GIN_MODE=release \
    DB=/data/restaurants.db

WORKDIR /app
COPY --from=build /out/bumped /app/bumped

USER app
EXPOSE 8083
ENTRYPOINT ["/app/bumped"]
