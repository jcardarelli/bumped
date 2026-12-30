#!/bin/bash
# Produces the production bundle with the real Vite config and plugins.
# Output lands in dist/ inside the sandbox (discarded); a nonzero exit is
# the failure signal. Args: <path-to-node> <path-to-frontend-node-modules.tar>.
set -euo pipefail

# Absolutize the runner-provided paths first.
node_bin="$(realpath "${1:?node binary path required}")"
modules_tar="$(realpath "${2:?node_modules tarball required}")"

export PATH="$(dirname "${node_bin}"):${PATH:-}"

# Vite's config loader resolves imports from the config file's *real* path;
# runfiles entries are symlinks back into the execroot, which would escape
# the sandbox where node_modules does not exist. Rebuild a flat, symlink-free
# copy of the app under TEST_TMPDIR so everything resolves locally.
app_dir="${TEST_TMPDIR:?}/spa"
mkdir -p "${app_dir}"
cp -rL "${TEST_SRCDIR:?}/${TEST_WORKSPACE:?}/apps/frontend/src" "${app_dir}/"
cp -L "${TEST_SRCDIR}/${TEST_WORKSPACE}/apps/frontend/index.html" \
    "${TEST_SRCDIR}/${TEST_WORKSPACE}/apps/frontend/vite.config.ts" \
    "${TEST_SRCDIR}/${TEST_WORKSPACE}/apps/frontend/tsconfig.json" \
    "${TEST_SRCDIR}/${TEST_WORKSPACE}/apps/frontend/package.json" \
    "${app_dir}/"
tar -xf "${modules_tar}" -C "${app_dir}"

cd "${app_dir}"
node node_modules/vite/bin/vite.js build