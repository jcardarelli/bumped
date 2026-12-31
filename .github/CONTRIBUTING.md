# Contributing to Bumped

Thanks for contributing! Detailed architecture and API conventions live in [`AGENTS.md`](../AGENTS.md); this guide covers the contribution workflow.

## Local setup

Bumped requires Go 1.27+ and uses SQLite through pure-Go `modernc.org/sqlite` (no C compiler or CGO needed for normal builds and tests).

```sh
# Run the server (creates the database if it does not exist)
DB=/tmp/bumped.db go run ./apps/api/cmd/bumped

# Verify changes before opening a pull request
gofmt -w <changed-go-files>
go vet ./...
go test ./...
```

To match the test and security checks in Go CI exactly, also run (these must stay aligned with `.github/workflows/go-ci.yml`):

```sh
go test -race -covermode=atomic -coverprofile=coverage.out ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
```

Unlike normal builds and tests, `go test -race` requires CGO and a C compiler. If your local environment does not have one (for example, a default Windows setup), run `go test ./...` locally and rely on Go CI for race-enabled tests.

The server listens on `0.0.0.0:8083` and exposes `/ping` for health checks. See [`README.md`](../README.md) for Windows run commands, build instructions, and container usage.

For Helm changes, install Helm locally and run:

```sh
helm lint helm/bumped
helm template bumped helm/bumped >/dev/null
helm template bumped helm/bumped --set persistence.enabled=false,ingress.enabled=true,autoscaling.enabled=true >/dev/null
```

## Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/) for commit messages and pull request titles, such as `fix: handle empty chef name`, `feat: add restaurant filtering`, or `ci: tighten release workflow`.
- Bumped checks pull request titles with Semantic PR Lint and uses [semantic-release](https://semantic-release.gitbook.io/) to determine versions and release notes from commits on `main`. If merging with a merge commit, make sure the commit message on `main` follows Conventional Commits as well.
- Use a `feat:` commit for a minor release and `fix:` (or another fix-triggering commit type) for a patch release. Mark breaking changes with `BREAKING CHANGE:` in the commit body or `!` after the type/scope.
- Keep each PR focused on one logical change and fill out the pull request template, including Impact, Security, and Deployment Notes.
- All required checks and the active `main` ruleset must pass before merging.

## Database and schema changes

When adding or changing persisted fields:

- Add a goose migration in `libs/migrations/` (do not edit migrations that may already have run).
- Update SQL queries and `scanRestaurant` where relevant.
- Always write all columns explicitly in inserts/updates, since pre-goose databases may have nullable detail columns.
- Call out the migration and rollout impact in the pull request's Deployment Notes.

## API changes

The public API contract lives in [`openapi.yaml`](../openapi.yaml) at the repository root. When adding, removing, or changing a route or a request/response field:

- Update `openapi.yaml` in the same pull request — `go test ./...` fails when the router and the spec drift apart (`TestOpenAPISpecMatchesRoutes` in `apps/api/internal/server/openapi_test.go`).
- The `bazel` CI job lints the spec with Spectral as a native step (warnings fail the build). Run it locally with the exact CI invocation so your run reproduces CI — the CLI version is pinned in the root `package.json` and installed through pnpm:

```sh
pnpm install --frozen-lockfile --ignore-scripts
pnpm exec spectral lint openapi.yaml --ruleset .spectral.yaml --fail-severity warn
```

## Reporting bugs and security issues

Use the repository's bug report or feature request form for public issues. Report suspected vulnerabilities privately according to [`SECURITY.md`](SECURITY.md), and never include secrets or sensitive database contents in public issues.
