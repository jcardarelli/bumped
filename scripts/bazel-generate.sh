#!/bin/bash
# Regenerates every BUILD.bazel for the Go packages via gazelle. Run this
# before committing changes that add/move Go code or edit imports; CI fails
# on drift. Extra arguments are passed through to gazelle (e.g.
# ./scripts/bazel-generate.sh -index ./...).
#
# Hand-added attributes inside generated rules (e.g. the data = attachment
# that feeds openapi.yaml to the router/spec sync test) are preserved by
# gazelle; if a future gazelle release ever drops one, the CI drift check
# will surface it and the attribute must be re-added here.
set -euo pipefail

cd "$(dirname "${0}")/.."

# Prefer a native bazel; fall back to bazelisk (the documented install path,
# and what CI uses — it honors .bazelversion either way).
if command -v bazel >/dev/null 2>&1; then
  bazel_cmd=bazel
else
  bazel_cmd=bazelisk
fi

"${bazel_cmd}" run //:gazelle -- "${@}"