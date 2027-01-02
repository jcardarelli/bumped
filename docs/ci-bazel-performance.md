# CI performance & Bazel optimization notes

Written 2026-12-31 alongside PR #67 (Bazel consolidation); the consolidation
shipped as squash commit 98114a7 on main, and semantic-release cut v1.8.0
from it the same day. This doc is the post-merge backlog: measured
baselines, evaluated levers with verdicts, and re-measurement recipes so
future speed work starts from data, not vibes. Several follow-ups have
since been applied — D5, the cached govulncheck toolchain (PR #77); D7,
the cached no-nogo formatting binary (PR #90, superseded by D12); D8, the Bazel repository
cache (PR #91); and D9, the serialised first invocation (PR #92) — while
L1/L2/L4 below remain deferred on their stated triggers. A later change
(branch `chore/ci-bazel-go`) dropped `actions/setup-go` so the govulncheck
hygiene step ran on the Go SDK Bazel itself downloads through a small
helper (`//bazel/toolchain -- sdk-bin`), provisioning exactly one Go
toolchain; D14 reintroduced setup-go (version parsed from the `go_sdk`
pin) when that helper resolution measured 31-34s warm.

> **Update (2026-12-30, `chore/drop-react-spa`):** the React SPA and its
> rules_js/pnpm Bazel toolchain were removed; server-side rendering (htmx
> templates) is the UI direction. Every reference below to the SPA bundle,
> generated-client drift, frontend node_modules, pnpm-lock dep churn, or the
> Bazel-hosted Spectral lint is historical: those targets no longer exist,
> Spectral now runs as a native CI step over the root manifest pin, and none
> of the measurements were re-baselined against the reduced target set.

## Current shape

- One required workflow: `.github/workflows/ci.yml`, job `bazel`. Required
  contexts (ruleset `main`): `semantic-pr-lint`, `danger`, `bazel` — exact
  names, no patterns.
- Step order: checkout → bazelisk install → setup-go (Go version parsed
  from the `go_sdk` pin in MODULE.bazel; see D14) → pnpm/Node setup +
  background
  Spectral lint start (collected at the end, mirroring govulncheck; the
  setup actions are serial, only the lint shell is backgrounded) →
  BuildBuddy rc
  generation (remote cache + BES config, plus `build --repository_cache`
  pointing at `${RUNNER_TEMP}/bazel-repository-cache`, emitted before the
  BuildBuddy secret checks so keyless fork PRs still get it) →
  repository-cache restore (`actions/cache` keyed on `MODULE.bazel`,
  `MODULE.bazel.lock`, `go.mod`, `go.sum`, `.bazelversion`; exact key
  only, no restore-keys — see D8) → start
  background govulncheck (`actions/cache` binary keyed on the pinned
  version + OS/arch, `go install` only on cache miss — D5/PR #77;
  installed and run with the setup-go toolchain on PATH and
  `GOTOOLCHAIN=local`, no Bazel invocation of its own; the live
  vulnerability DB query overlaps the Bazel steps) → **drift gate (begins with a warm-up build of
  `//bazel/toolchain:toolchain` that loads the package graph for the
  test step — see D15 — then runs the cached,
  standalone `@gazelle//cmd/gazelle` executable from `/tmp/gazelle-cache`,
  invoked as `update -bzlmod -repo_config <cached WORKSPACE>`, plus
  `bazelisk mod tidy` + `git diff --exit-code`; on cache miss, builds the
  executable and the generated repo_config once with `bazel build` and
  caches both)** → `bazel test //...`
  (Go tests carry `-race` via `.bazelrc`; `go vet` rides along through the
  rules_go nogo analyzers; the formatting test
  `//bazel/toolchain:toolchain_test` rides along too — see D12) → build the OCI image (shipped
  `race=false`/`pure` config enforced by the `bazel/oci.bzl` transition; see D13) and docker-smoke it (D11) → collect the background
  govulncheck and
  Spectral results (wait for their exit-status files and propagate them;
  run even when earlier steps fail via `!cancelled()`).
- `concurrency` cancels in-progress runs per ref except on `main`.

## Measured baselines (GitHub ubuntu-latest, Dec 2026)

Old world (parallel path-filtered workflows, pre-#67):

| Workflow | Duration | Notes |
|---|---|---|
| Go CI | 108–116s | the long pole |
| Frontend | 21–31s | |
| Helm | 25–42s | |
| Docker Image | 38–68s | dropped in #67 |
| **Wall clock, Go-only PR** | **~90–110s** | other languages *skipped* by `dorny/paths-filter` |

New world (one job, everything; measurements below are from the PR #67
baseline, before PR #69 expanded the drift gate):

| Scenario | Total |
|---|---|
| Steady state — empty commit `b9e0cd8`, exact cache-key hit, zero changes | **205s** |
| Dependency-changing PR (restore-keys fallback + npm extension re-eval) | 272s / 332s |

Steady-state breakdown (PR #67 baseline, before PR #69; these are historical
measurements, not a fresh baseline for the expanded drift gate):

| Step | Time | Comment |
|---|---|---|
| Setup (checkout, setup-go, bazelisk) | ~8s | |
| Bazel cache restore/extract | 31s | tar of `~/.cache/bazel` |
| gofmt + vet + govulncheck | ~34s | ~24s of it is govulncheck tool-fetch silence before first output |
| **Drift gate (cached gazelle binary)** | **~5–10s** | **Gazelle executable + generated repo_config cached via `actions/cache` (keyed on gazelle version, OS/arch, and hashes of `MODULE.bazel*`/`go.mod`/`go.sum`); runs standalone without Skyframe analysis. On cold cache, `bazel build @gazelle//cmd/gazelle` takes ~60s once.** |
| `bazel test //...` | 48s | floor: loading/analysis of ~23 targets with every test cached |

### Current steady state (Jan 2027, after #89–#92)

| Run | Cache state | Wall | Long pole |
|---|---|---|---|
| #90 main (`53233831507`) | repository cache did not exist; formatting cold | ~119s | formatting build 72s elapsed (3.6s critical path) |
| #91 PR (`53234774228`) | repository cache cold (new); formatting hit | ~128s | drift step 87s waiting on the background `sdk-bin` lock (D9) |
| #92 PR (`53235679277`) | repository cold (restore raced the #91 main save by 5s); formatting hit | ~102s | foreground SDK resolution 50.1s elapsed; drift back to 2s |
| #92 main (`53236456869`) | repository warm; formatting hit | ~67s | SDK resolution 14.4s elapsed; test 7.4s |

Warm steady state is now ~67s wall, down from the 205s PR #67 baseline
above. The residual first-invocation cost is Skyframe analysis and
repository extraction on a fresh runner, not fetches or action
execution: critical paths throughout these runs are 1–4s.

Why the regression vs the old 90s is mostly *by design*: every PR now
exercises Go + SPA bundle + client-drift + OpenAPI lint + helm under one
check, serialized in one job, instead of running only the languages whose
paths matched. Coverage per minute went up; wall clock went up with it.

## Lever inventory (evaluated 2026-12-31; none applied)

### L1 — conditional drift step: DEFERRED, leaning rejected (superseded by cached gazelle binary)

Idea: skip `bazel run //bazel:gazelle` when the PR touches no Go inputs
(`apps/**/*.go`, `libs/**/*.go`, `go.mod`, `go.sum`, `**/BUILD.bazel`,
`.bazelversion`, `MODULE.bazel*`). Saves ~60s on most PRs.

The principled case for it: the drift gate's outcome depends *only* on repo
inputs — if none of those changed, BUILD staleness is arithmetically
impossible, so the check is vacuous, not merely unnecessary. (Contrast
govulncheck, which must always run: its result depends on external time.)

The smells that decided against it *at this scale*:

1. The glob list is a second source of truth for "what feeds gazelle" and
   can rot — the failure mode this step exists to catch would now have a
   new hiding place. Partially self-healing (next Go-touching PR re-runs
   it), partially invisible.
2. Green stops meaning "fully verified": a required context that sometimes
   silently no-ops needs a permanent footnote.
3. Two trigger types complicate the logic: `pull_request` diffs against the
   base ref; `push: main` needs different (or always-on) semantics. Getting
   the push path wrong means main merges stale BUILDs behind a green check.

**Update (2026-12): The cached gazelle binary approach (implemented in PR
#83) eliminates the ~60s Skyframe analysis on cache hits by running a
pre-built gazelle binary instead of `bazel run //bazel:gazelle`. The drift
gate now takes ~5–10s on cache hits, making conditional skipping less
urgent. The cache is keyed on gazelle version + OS/arch plus hashes of the
module inputs, so it persists across PRs and branches and rebuilds when
dependencies change.**

Revisit trigger: suite grows enough that even the fast drift gate stings,
AND filter maintenance gets automated (owned paths, query-derived triggers).

### L2 — parallel jobs within the one workflow: DEFERRED (growth lever)

Split into e.g. `hygiene` (native go steps, no bazel cache) ∥ `drift` ∥
`bazel`. Wall clock becomes `max(jobs)` plus per-job fixed taxes:

| Per-job tax | Time |
|---|---|
| Runner provisioning + checkout + setup | ~10–20s |
| Cache restore/extract (each bazel job pays it independently) | ~31s |
| Bazel loading/analysis floor | ~30–48s |

Ceiling at current scale: ~140–150s steady state (buys ~1 minute), better
on dep-churn runs where the slow phases are independent (~330s → ~220s
rough estimate). Constraints that make it more expensive than it looks:

- Required-status-checks are exact-name only. Splitting forces either a
  longer required-context list (every future rename = ruleset edit) or an
  aggregator job with `needs:` — and the aggregator is a known footgun: a
  *skipped* upstream makes it skip too, the required check never reports,
  and PRs hang unmergeable. Needs `if: always()` plus explicit pass/fail
  logic.
- Impact-based skipping/parallelism pays off at monorepo scale with
  query-driven target selection; at 9 tests / 23 targets it mostly
  multiplies fixed taxes.

Revisit trigger: a second language/service lands (Python service, real
container smoke via rules_oci), or sustained complaints about >4 min waits
after L1-class quick wins are exhausted. First bigger move in that world:
remote cache (BuildBuddy OSS / self-hosted) before job surgery.

### L3 — accept status quo: CURRENT DECISION (D1)

3.5 min for a gate that checks five concerns in one shot is acceptable at
this repo's size and cadence. Ship #67 unchanged.

### L4 — adopt `masorange_rules_helm` for the helm check: DEFERRED (D2)

Evaluated 2026-12-31 against masorange/masorange_rules_helm v1.9.0 (Sep
2026): BCR-published, Apache-2.0, explicit Bazel `>=7.0.0` compatibility
with examples built on 7.x/8.x/9.x by BCR presubmit (uses `rules_shell`
like us); managed `helm` toolchains would replace our hand-pinned archive +
`bazel/toolchains/helm.BUILD`. Maintenance reality: single org, ~65 stars, last
push ~3 months before evaluation, 1 open issue.

Coverage analysis vs `helm/bazel/chart_checks.sh` (lint + two template
renders): they ship `helm_chart`/`chart_srcs` packaging and
`helm_lint_test` (covers the lint half natively) but **no
render/template rule** — the double-render smoke check would remain a thin
wrapper on their toolchain binary. Net: the script shrinks (~12 → ~8 lines,
it does not disappear) in exchange for a module dependency pulling
`aspect_bazel_lib`, `rules_pkg`, and `rules_oci` into the graph for a
CI-only lint check. Trade is negative at current scale.

Revisit triggers (any one flips the calculus):

1. OCI chart publishing becomes real — `helm_chart` + `helm_push` + digest
   stamping earn the dependency, merging with the rules_oci container-smoke
   backlog item.
2. The chart grows enough to need values stamping / per-environment
   matrices / sops secrets — their actual feature surface becomes
   load-bearing.
3. The project gains maintainers/traction.

Migration sketch when triggered (~1–2h): `bazel_dep` v1.9.0+ →
`chart_srcs` + `helm_lint_test` for lint → thin render wrapper on their
toolchain → delete our helm `http_archive` and `bazel/toolchains/helm.BUILD` →
re-verify `//...` and update AGENTS.md.

## Evaluated and rejected (with evidence — don't re-litigate without new data)

- **Cache the govulncheck vulnerability DB.** govulncheck v1.11.0 has *no*
  local DB: it queries `https://vuln.go.dev` live per module (`-db` flag;
  verified against the v1.11.0 module source). A `~/.cache/govulncheck`
  actions/cache step was drafted and reverted — the directory is never
  created. Remaining cost (~5–7s) is the live query; a `-db=file:///`
  self-hosted mirror is pure ops burden at this scale. *The tool-build half
  (~10–25s: `go run ...@version` recompiles x/vuln + x/tools on every fresh
  runner) is separate and is now cached as a binary — see D5.*
- **Split Go tests further.** Longest is `server_test` at 10.2s *with*
  `-race`; granularity already matches package boundaries; Bazel caches and
  parallelizes each independently. Source restructuring for sub-package
  splits fights repo conventions for no signal.
- **Move hygiene steps (gofmt/vet/govulncheck) into Bazel targets.**
  golangci-lint-style tooling drives `go/packages`, which wants a real
  GOROOT/GOMODCACHE the sandbox doesn't provide; ~40s saving doesn't justify
  the fragility. They stay native steps in the same job (single context
  preserved). If a linter is ever adopted, it goes here — see the separate
  golangci-lint follow-up note.
- **Remote cache now.** Legitimate at monorepo scale, an ops commitment for
  a 4-minute loop. Listed under L2's revisit trigger instead. *Superseded by D4: BuildBuddy hosted remote cache + BES adopted via PR #73.*
- **Remote execution (BuildBuddy shared workers).** Tried for `main` pushes in
  #83 (Team-tier trial: `--remote_executor` + `--spawn_strategy=remote,local`),
  narrowed in #86 after the first failure, pulled after the second. Two
  independent worker-image incompatibilities, both deterministic:
  1. Remote `GoLink` of a race-enabled binary fails — cgo external linking
     needs the host `libresolv`, which the workers lack (`undefined reference
     to res_search`; main run after #85, 2027-01-01).
  2. Remotely executed test binaries fail at startup — they are linked
     against the runners' newer glibc, and the workers' `libc.so.6` predates
     it (`GLIBC_2.32`/`GLIBC_2.34 not found`; main run after #86).
     `--strategy=GoTest=local` does not prevent this: Bazel's test-execution
     actions are not in the `GoTest` strategy category, so they fall through
     to the global `--spawn_strategy`.
  The upside never materialized either: the same invalidated change took
  18.0s with everything local vs 18.2s with 20 actions executed remotely —
  per-action round-trip overhead cancels the parallelism at ~20–40 actions
  per run. Remote cache + BES (D4) are unaffected and remain the win (PR test
  steps: 274 cache hits, 16.2s). Revisit triggers: a worker image with glibc
  >= the runners' and libresolv present (or a custom executor image), a
  target set large enough that GoCompile dominates the run, and a verified
  mechanism to keep test actions local. *Decision: D6.*

## Re-measurement recipes

Full-run duration + per-step breakdown from logs (the parsing that produced
the tables above):

```bash
gh run list --branch <branch> --workflow ci.yml --limit 5 \
  --json databaseId,createdAt,updatedAt,conclusion
gh run view <id> --log | sed 's/\x1b\[[0-9;]*m//g' | python3 -c '
import sys, re
from datetime import datetime
bounds = {}
for line in sys.stdin:
    m = re.match(r"bazel\t(.*?)\t(2026-\d\d-\d\dT[\d:.]+Z)", line)
    if not m: continue
    t = datetime.fromisoformat(m.group(2).replace("Z", "+00:00"))
    lo, hi = bounds.get(m.group(1), (t, t))
    bounds[m.group(1)] = (min(lo, t), max(hi, t))
prev = None
for s, (lo, hi) in sorted(bounds.items(), key=lambda kv: kv[1][0]):
    gap = f" (+{(lo-prev).total_seconds():.0f}s)" if prev else ""
    print(f"{s[:44]:46} {(hi-lo).total_seconds():5.0f}s{gap}")
    prev = hi'
```

Steady-state (exact cache-key hit) trick: push an empty commit
(`git commit --allow-empty`) and confirm the log shows
`Cache restored from key: bazel-Linux-<full-hash>` with no restore-keys
fallback. Dep-churn worst case: touch `pnpm-lock.yaml` or bump a pin.

Local verification loop (WSL; `$VAR` interpolation through the bash bridge
is unreliable — use literal paths):

```bash
wsl.exe -d Ubuntu-24.04 -- bash -lc 'export PATH="$HOME/.local/bin:$PATH";
  rsync -a --delete --exclude .git --exclude node_modules \
    /mnt/c/Users/john/code/bumped-wt/feat-bazel/ ~/bzl-verify/ &&
  cd ~/bzl-verify && chmod +x helm/bazel/chart_checks.sh &&
  bazelisk test //...'
```

## Decision log

- **D1 (2026-12-31):** keep the drift gate unconditional and the job serial;
  ship PR #67 at ~3.5 min steady state. L1/L2 are backlog, not omissions —
  revisit on the triggers stated above. *Executed:* squash-merged as 98114a7,
  released as v1.8.0.
- **D2 (2026-12-31):** defer `masorange_rules_helm` adoption (L4); keep the
  hand-pinned helm archive + `chart_checks.sh` until an OCI-publishing /
  chart-growth / traction trigger fires.
- **D3 (2026-12-31, post-merge):** refreshed this doc against merged main
  (98114a7); baselines and lever verdicts unchanged. The benchmark empty
  commit (`b9e0cd8`) lived only on the PR branch and vanished in the squash
  — harmless, and the empty-commit measurement trick below remains valid for
  future steady-state checks.
- **D4 (2026-12-31):** adopt BuildBuddy *hosted* remote cache + BES for the
  `bazel` job (PR #73), reversing the earlier "Remote cache now" deferral.
  The `actions/cache` restore is removed; a runtime-generated `--bazelrc`
  carries `--remote_cache`/`--bes_*` so the API key never enters argv (and
  thus the uploaded BES command line). Flags are skipped entirely when
  `BUILD_BUDDY_API_KEY` is unset (fork PRs / secret not yet added), so CI
  degrades to uncached instead of failing — note a BES upload failure *is*
  fatal once the key is present. *Action required:* add the
  `BUILD_BUDDY_API_KEY` repository secret to enable caching/telemetry.
- **D5 (2026-12-31):** cache the compiled `govulncheck` binary
  (`~/go/bin/govulncheck`, `actions/cache` keyed on pinned version + OS/arch)
  and `go install` only on cache miss. The scan runs in the background from
  the start of the job and its result is collected after `bazel test`, so the
  tool build (cold cache) and live DB query overlap the drift gate and Bazel
  step instead of adding to wall clock. The vulnerability DB query stays live
  (caching results would hide new advisories), and the workflow still calls
  the binary directly — no Bazel target, since `govulncheck` has no Bazel
  support (golang/go#61494, unplanned: rules_go's package driver does not
  supply module-version mappings) and a cached `bazel test` result would go
  stale exactly as the DB changes.
- **D6 (2027-01-01):** pull remote execution entirely; keep remote cache +
  BES. The trial shipped in #83, was narrowed in #86 (GoLink/GoTest pinned
  local), and still failed on the next main run — Bazel's test-execution
  actions are not covered by `--strategy=GoTest`, and the workers' glibc is
  older than the runners', so runner-linked test binaries cannot start there.
  With the compile offload measured at ~0s at this repo's scale, the trial
  had no remaining upside. Evidence and revisit triggers: "Evaluated and
  rejected" above. *Executed:* this PR; watch the first main run after merge
  for green.
- **D7 (2027-01-02):** make the formatting helper cheap to build, then cache
  it. The `//bazel/toolchain` build spent 97 actions (79 of them compiling
  the rules_go nogo analyzer bundle as a tool) on a stdlib-only helper;
  tagging it `no-nogo` cuts the cold build to 13 actions (~19s → ~12s
  locally). On CI the cold build still takes ~45s elapsed, but that is
  Skyframe analysis and repository-fetch time (critical path only ~4s),
  not action execution — and it is shared with the `bazel test` step that
  follows on the same output base, so the action count is what dropped.
  `check-fmt` now formats in-process with `go/format` instead of
  shelling out to the SDK's gofmt, so the binary is self-contained and CI
  caches it via `actions/cache` (keyed on the helper sources plus module
  inputs), running it directly on a hit — no Bazel analysis or build at
  all. `sdk-bin` still goes through Bazel (background, overlapped), and
  now also benefits from `no-nogo`. The helper loses `go vet` coverage —
  accepted: it is a single stdlib-only CI tool, not shipped code. *Executed:*
  this PR (run 53232145922 on a cold cache: 1m27s total, vs 2m22s–2m55s on
  recent main runs); measure the warm-cache formatting step on the first PR
  after merge — the merge-to-main run itself is expected to miss, since
  PR-branch caches are not visible to the default branch.
- **D8 (2027-01-02):** cache Bazel's downloaded external archives with
  `--repository_cache` in the generated rc (a fixed path under
  `${RUNNER_TEMP}`, emitted before the BuildBuddy secret checks so fork
  PRs without a key still get it), restored via `actions/cache@v6` keyed
  exactly on `MODULE.bazel`, `MODULE.bazel.lock`, `go.mod`, `go.sum`, and
  `.bazelversion` — every input that pins a fetch, so a dependency bump
  invalidates rather than serving stale repositories; no `restore-keys`
  fallbacks, by the same reasoning. Verified locally in WSL that the
  `build`-scoped rc line is accepted by `build`, `run`, `cquery`,
  `mod tidy`, and `info` alike, and that building only
  `//bazel/toolchain:toolchain` populates ~543M of archives (Go SDK,
  rules archives, and go module downloads) — so cache save/restore time
  is the main risk to a net win and is unmeasured until warm runs exist.
  Known caveat: `go_deps` module fetching is driven by the `go` tool
  rather than plain `http_archive` fetching and may bypass the
  repository cache wholly or partly, so the expected win is the SDK and
  rules archives unless warm-run logs show otherwise; Skyframe analysis
  (~40–70s per invocation on a fresh runner) is not a fetch and may
  dominate regardless. *Executed:* this PR; the PR run itself is cold
  (readonly BuildBuddy key on PRs, per-branch `actions/cache` scope),
  so the warm-cache effect is measured on the next PR after merge.
  *Validated:* the #92 merge-to-main run (`53236456869`) restored the
  cache in 7s (~293MB) and foreground SDK resolution fell from 50.1s
  elapsed cold (#92 PR) to 14.4s warm.
- **D9 (2027-01-02):** serialise the first Bazel invocation. Resolving the
  SDK bin used to run inside the background govulncheck shell, where it
  grabbed the Bazel server lock on a fresh runner and made the drift
  gate's `mod tidy` wait ~85s for an invisible process (#91 PR run
  53234774228: drift step 87s, background `sdk-bin` build 84.8s elapsed
  with a 4.6s critical path; pre-existing behaviour from backgrounding
  govulncheck in D5, not introduced by #91). The `sdk-bin` resolution now
  runs in the foreground as its own step (publishing `SDK_BIN` via
  `GITHUB_ENV`), and the backgrounded part is only the `go install`/scan,
  which needs no Bazel invocation and still overlaps drift+test. The cold
  fetch/analysis cost is unchanged — it is paid exactly once either way —
  but it is now attributed to the step that pays it, the drift step shows
  only its own work, and an SDK-resolution failure fails fast at its own
  step instead of surfacing at the collect step after the tests.
  *Validated:* on the #92 merge-to-main run the drift step took 3s
  (vs 87s on the #91 PR run) with the full cost visible in the
  foreground resolution step.
- **D10 (2027-01-02):** *evaluated and rejected for now* — hosting the
  Spectral lint in Bazel via `aspect_rules_js` (evaluation PR #94:
  hermetic Node 24.9.0 toolchain, `npm_translate_lock` over the root
  lockfile, `//:spectral_test` through a first-party CJS entry wrapper).
  It works (warm test 0.8–1.2s, corrupted-spec negative test fails
  correctly, local cold fetch+link 12.4s), but the CI run measured a
  2m3s job vs 1m28s for the native backgrounded lint in PR #93: the
  `bazel test` step took 18.9s elapsed (1,137 processes, mostly linking
  the npm tree locally on a read-only-key PR run), and the MODULE change
  itself invalidated the repository, formatting-toolchain, and gazelle
  caches for that run. Warm steady state would likely converge near the
  native approach's (setup actions removed, link actions remote-cached
  after a main run), so the expected saving is within noise, while the
  costs are permanent: a larger module graph, lockfile-change extension
  re-evaluation, an empty `onlyBuiltDependencies` declaration, and a
  near-term `aspect_rules_js` → `rules_js` v4 rename migration. The #78
  trigger remains the revisit condition: a real Bazel-hosted JS workload
  beyond this one lint CLI. PR #94 closed unmerged; this entry is its
  surviving record.
- **D11 (2027-01-02):** build the container image in Bazel with
  `rules_oci 2.3.5`, smoke-test it in CI, and remove `ko` entirely.
  `oci.pull` pins the former `.ko.yaml` base (`cgr.dev/chainguard/static`,
  `latest-tzdata` by digest) for both linux/amd64 and linux/arm64; a
  `tar.bzl` layer carries the `go_binary` (entrypoint `/bumped_/bumped`,
  the rules_go output layout); the per-arch images are built through a
  `--platforms` transition adapted from the upstream multi-architecture
  example and aggregated by `oci_image_index`; `oci_load` needs
  `format = "oci"` for an index (the docker format rejects index media
  types). The transition itself pins `race=false` + `pure`, because the
  generated rc and `.bazelrc` enable race at build/test scope and the
  image must never ship a race-instrumented binary (race+pure also
  fails analysis outright, which is how this was caught locally); the
  image targets are `manual`-tagged so `bazel test //...` does not build
  them, and CI builds the tarball explicitly. All of this wiring lives
  in the `multi_arch_oci_image` macro in `bazel/oci.bzl` (the cmd
  BUILD file is one macro call), and the CI smoke (`bazel/oci_smoke.sh`)
  asserts the index architectures structurally while running the single-arch
  docker-format tarball: `docker load` of the OCI-layout index tarball
  reported success on the runner but did not register a runnable tag
  (no containerd snapshotter), which the first multi-arch CI run hit. Locally (WSL) the first single-arch image
  build took 26.6s elapsed for the new config; the multi-arch index was
  verified to contain arm64+amd64 manifests with an AArch64 ELF
  (machine 183) in the arm64 layer, layers contain only the executable
  (0755, statically linked and stripped by rules_go defaults), and the
  extracted amd64 binary serves `/ping`. `ko` is gone (`.ko.yaml`
  deleted): nothing published images from CI before (the release
  workflow is semantic-release only and the helm chart references a
  plain local `bumped` image), so no publish migration was needed;
  `oci_push` becomes relevant only if a registry publish ever appears,
  which is also when the L4 masorange trigger comes into scope. Known
  delta vs the old `ko` build: no trimpath (no such rules_go config
  flag in 0.66).
- **D12 (2027-01-02):** move the formatting check into the Bazel loop as
  `//bazel/toolchain:toolchain_test`. Formerly CI ran a cached standalone
  `check-fmt` binary over the checkout (D7), with a Bazel miss-build plus
  binary-location plumbing on cache misses. Formatting is a pure function
  of the source inputs, so Bazel result caching is correct, the marginal
  cost inside `bazel test //...` is ~0 (the test step's analysis is
  already paid), and the toolchain cache/miss-build steps are deleted.
  The test receives every repo `.go` file as data via the root
  `//:go_sources` filegroup, which aggregates a per-package `go_srcs`
  filegroup from each Go package (a root glob cannot cross subpackage
  boundaries; a new Go package must add its `go_srcs` to the aggregate or
  its files escape the check). Two details matter: runfiles materialize
  data files as symlinks, so `goFilesUnder` now includes symlinked `.go`
  files (it still does not descend symlinked directories), and the test
  fails if it finds zero files rather than passing vacuously. The
  helper's `sdk-bin` subcommand is unchanged and still serves the
  govulncheck Resolve step (D9); govulncheck itself stays a native
  background step per D5 (no rules_go support, live vuln DB staleness).
  *Executed:* this change; validate on the PR run and watch the first
  main run after merge.
- **D13 (2027-01-02):** route the single-arch amd64 tarball through the same transition as the index, closing the D11 gap where `image_load_amd64` hung directly off `:image` and inherited the caller's command-line config (so correctness depended on CI passing `--race=false --pure` on the Build OCI step), and compiled a second, host-configured amd64 `:bumped` distinct from the index's amd64 branch (`cquery` showed 3 configured `:bumped` targets across both tarballs). `_multi_arch` is now instantiated a second time with `platforms = [":linux_amd64"]` as `:image_amd64`, and `oci_load` points at it; the union drops to 2 configured targets and the shipped config is enforced by the transition on both legs regardless of caller flags (verified by building both tarballs under a `--race` command line and inspecting the extracted binary: `CGO_ENABLED=0`, no `-race`, vs. `-race=true`/`CGO_ENABLED=1` for a host race build). The test and image steps deliberately remain separate Bazel invocations: merging them was evaluated and deferred — it would save only one cold analysis (~1.6s in run 53249835034) while forcing `--remote_download_all` onto the test invocation and building both arches even when tests fail; revisit if analysis cost grows. CI drops the CLI overrides and keeps `--remote_download_all`.
  *Executed:* this change; validate on the PR run and watch the first main run after merge.
- **D14 (2027-01-02):** provision govulncheck's Go via `actions/setup-go`
  at the `go_sdk` version parsed from MODULE.bazel, and delete the
  Resolve Go SDK bin step plus the helper's `sdk-bin` subcommand. This
  reverses `chore/ci-bazel-go`'s one-toolchain decision: that change's
  drift objection is now closed mechanically (version parsed from the
  single pin, `GOTOOLCHAIN=local` retained so a `go.mod` move ahead of
  the pin fails loudly), and the measured cost of the Bazel-mediated
  resolution had grown to 31s warm (run `53246004733`), 34s on the #97
  merge-to-main run (`53249835034`), and 50-85s cold historically — for
  an invocation whose entire output was a directory path. The step was
  the job's first Bazel invocation on the formatting-cache-hit path, so
  it paid cold server startup and a `race=false`-configured analysis
  that the drift/test steps then largely re-paid in their own configs
  (the test step's analysis was ~5s warm-server vs ~20s cold; cf. D13's
  ~1.6s merged-analysis estimate on the same run, where Resolve had
  already warmed the server). The PR run (`53252917121`) then measured
  the transfer directly: setup-go took ~1s (runner tool-cache hit),
  the drift gate absorbed the first-invocation cost (19s vs 3s when
  Resolve warmed the server), and the test step lost the warmed-server
  benefit (44s elapsed, 3.7s critical path, vs 20s on the comparable
  #97 PR run) — the cold-cache segment total is unchanged (63s → 64s),
  so the expected warm-main saving is revised to ~0-10s, not the
  step's full duration and not the ~10-20s initially estimated. Costs
  accepted: a second SDK copy is downloaded per run (setup-go's, in
  addition to Bazel's via the repository cache), and setup-go's module
  cache is disabled (`cache: false`) since no native step uses the
  workspace module cache. The background govulncheck shell no longer
  invokes Bazel at all, so D9's server-lock contention class is gone
  structurally rather than by serialisation. *Executed:* this change;
  the PR run above is the cold-cache measurement, and the warm-main
  saving (~0-10s expected) should be confirmed on the first main run
  after merge and this entry corrected if it lands outside that range.
  *Correction from the first main run (`53253555701`, segment vs the
  #98 main run `53251189498`):* the prediction missed — setup-go 2s +
  drift 22s + test 48s = 72s vs Resolve 34s + drift 2s + test 14s =
  50s, i.e. ~22s *slower*, not ~0-10s faster. Root cause: `bazel mod
  tidy` loads the module graph but does not configure targets, so it
  does not warm the Skyframe package/target loading the test step
  needs; that loading was previously paid once by Resolve's
  `race=false` build and shared. D14's setup-go change itself (native
  govulncheck toolchain, no `sdk-bin`) is unaffected — only the
  assumption that the drift step would absorb the first-invocation
  cost was wrong. See D15 for the fix.
- **D15 (2027-01-02):** restore the warmed server deliberately, inside
  the drift gate: the drift step now begins with `bazelisk build
  --@rules_go//go/config:race=false //bazel/toolchain:toolchain`, the
  same tiny target and configuration the deleted Resolve step built,
  minus the `run` and the `--remote_download_all` (the binary is
  discarded; only the package-loading side effect matters). This is
  the D9 pattern (first invocation serialised in the foreground)
  applied where the warming is actually consumed, and it keeps
  govulncheck fully native — no `sdk-bin` resurrection. Expected
  segment back to the pre-D14 shape (~50s warm-main: warm-up ~30s +
  drift ~3s + test ~15s); validate on the PR run, then the first main
  run, and correct this entry if the segment lands outside ~45-60s.
- Related backlog tracked elsewhere: `bazel coverage`, tuned
  golangci-lint adoption (org note of 2026-12-30).
