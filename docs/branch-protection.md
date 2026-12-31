# Branch Protection

The `main` branch is protected with the following required status checks.
These are configured in the GitHub repository settings (Settings → Branches →
Branch protection rules → `main`).

## Required Status Checks

| Check | Source | Purpose |
|---|---|---|
| `bazel` | `.github/workflows/ci.yml` | Builds and tests every language (Go, frontend SPA, Spectral lint, helm chart) plus hygiene (gofmt, vet, govulncheck) |
| `semantic-pr-lint` | `.github/workflows/semantic-pr-lint.yml` | Enforces Conventional Commits format on PR titles |
| `danger` | `.github/workflows/danger.yml` | Enforces the pull request template in `.github/pull_request_template.md` |

## Retired Checks

The following checks were removed when CI was consolidated into the single
`bazel` check (PR #67). They must be deleted from the branch protection rule
to allow PRs to merge:

| Removed Check | Replaced By |
|---|---|
| `build` | `bazel` |
| `test` | `bazel` |
| `lint-and-template` | `bazel` (via `//helm:chart_checks` test target) |

## Other Settings

- **Require branches to be up to date**: enabled
- **Require conversation resolution before merging**: enabled (recommended)
- **Require signed commits**: not required
- **Allow force pushes**: disabled
- **Allow deletions**: disabled

## Updating

When adding or removing CI workflows, update the required checks list here
and in the GitHub repository settings.
