# services/

Home for non-Go services in the bumped monorepo (e.g. ingest workers,
sidecars written in languages other than Go). Existing code lives under
`apps/` (api, cli, frontend) with shared Go packages in `libs/`; new
non-Go services go here, not into those trees.

## Conventions

- One directory per service; each service owns its own dependency manifests
  (e.g. `pyproject.toml`, `package.json`, `go.mod`) and build tooling. Never
  share manifests across service directories.
- JavaScript/TypeScript packages use **pnpm** with the version pinned via the
  `packageManager` field in their `package.json` (strict installs, one
  lockfile per package). This keeps every service a self-contained unit that
  a future Bazel migration can adopt package-by-package.
- Services communicate only through the shared contracts at the repository
  root (`openapi.yaml` today). Consumers generate typed clients from the
  spec (see `apps/frontend/package.json` → `gen:api`) and commit the generated
  output; importing another service's source code across a language boundary
  is not allowed.
- Each service gets its own path-filtered CI workflow under
  `.github/workflows/` and, once it needs deployment artifacts, its own job
  in the release/docker workflows (or a chart under `helm/`).
- New services start minimal: scaffold, contract-driven client, CI. Do not
  introduce cross-service orchestration tooling until there is demonstrated
  need for it.
