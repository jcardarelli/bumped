#!/bin/bash
# Type-checks the SPA with tsc --noEmit against the hermetic pnpm install.
# Args: <path-to-node> <path-to-frontend-node-modules.tar>.
set -euo pipefail

# Absolutize the runner-provided paths, then pin cwd to this package's
# runfiles directory: the test runner does not guarantee a starting cwd.
node_bin="$(realpath "${1:?node binary path required}")"
modules_tar="$(realpath "${2:?node_modules tarball required}")"
cd "${TEST_SRCDIR:?}/${TEST_WORKSPACE}/apps/frontend"

export PATH="$(dirname "${node_bin}"):${PATH:-}"

tar -xf "${modules_tar}" -C .

node node_modules/typescript/bin/tsc --noEmit