#!/bin/bash
# Regenerates the typed API client from ../../openapi.yaml and fails when it
# differs from the committed src/api/schema.d.ts.
# Args: <path-to-node> <path-to-frontend-node-modules.tar>.
set -euo pipefail

# Absolutize the runner-provided paths, then pin cwd to this package's
# runfiles directory: the test runner does not guarantee a starting cwd.
node_bin="$(realpath "${1:?node binary path required}")"
modules_tar="$(realpath "${2:?node_modules tarball required}")"
cd "${TEST_SRCDIR:?}/${TEST_WORKSPACE}/apps/frontend"

export PATH="$(dirname "${node_bin}"):${PATH:-}"

tar -xf "${modules_tar}" -C .

node node_modules/openapi-typescript/bin/cli.js ../../openapi.yaml -o generated-schema.d.ts

if ! diff -u src/api/schema.d.ts generated-schema.d.ts; then
  echo "src/api/schema.d.ts is stale; run 'pnpm run gen:api' in apps/frontend/ and commit the result." >&2
  exit 1
fi