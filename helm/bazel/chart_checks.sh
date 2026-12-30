#!/bin/bash
# Lints the chart and renders it twice (defaults; optional features enabled),
# mirroring the old helm-ci.yml job. Args: <path-to-helm>.
set -euo pipefail

# Absolutize the runner-provided paths, then pin cwd to this package's
# runfiles directory: the test runner does not guarantee a starting cwd.
helm_bin="$(realpath "${1:?helm binary path required}")"
cd "${TEST_SRCDIR:?}/${TEST_WORKSPACE}/helm"

"${helm_bin}" lint bumped
"${helm_bin}" template bumped bumped >/dev/null
"${helm_bin}" template bumped bumped \
  --set persistence.enabled=false,ingress.enabled=true,autoscaling.enabled=true \
  >/dev/null