#!/bin/bash
# Lints openapi.yaml with the pinned Spectral CLI installed from the root
# package.json. Args: <path-to-node> <path-to-ci-node-modules.tar>.
set -euo pipefail

# Absolutize the runner-provided paths, then pin cwd to this package's
# runfiles directory: the test runner does not guarantee a starting cwd.
node_bin="$(realpath "${1:?node binary path required}")"
modules_tar="$(realpath "${2:?node_modules tarball required}")"
cd "${TEST_SRCDIR:?}/${TEST_WORKSPACE}"

export PATH="$(dirname "${node_bin}"):${PATH:-}"

mkdir -p nm-extract
tar -xf "${modules_tar}" -C nm-extract

node nm-extract/node_modules/@stoplight/spectral-cli/dist/index.js \
  lint openapi.yaml --fail-severity warn