#!/bin/bash
# Smoke-tests the built OCI image: asserts the multi-arch index lists
# amd64+arm64, loads the single-arch docker-format tarball (docker load
# of the OCI-layout index tarball does not reliably register the tag on
# daemons without the containerd snapshotter), runs it, and checks /ping.
# Args: <index-tarball> <amd64-tarball>
# Requires: bash, jq, tar, docker, curl (all present on GitHub ubuntu runners).
set -euo pipefail

index_tarball="${1:?index tarball path required}"
amd64_tarball="${2:?amd64 tarball path required}"

index_dir="$(mktemp -d)"
trap 'rm -rf "${index_dir}"' EXIT
tar -xf "${index_tarball}" -C "${index_dir}"
inner_digest="$(jq -r '.manifests[0].digest | split(":")[1]' "${index_dir}/index.json")"
archs="$(jq -r '[.manifests[].platform.architecture] | sort | join(",")' \
  "${index_dir}/blobs/sha256/${inner_digest}")"
if [[ "${archs}" != "amd64,arm64" ]]; then
  echo "::error::expected index architectures amd64,arm64, got: ${archs}"
  exit 1
fi
echo "index architectures: ${archs}"

docker load --input "${amd64_tarball}"
docker run --detach --name bumped-smoke --rm \
  --env DB=/tmp/bumped.db --publish 8083:8083 bumped:latest
response=""
for _ in $(seq 1 30); do
  response="$(curl -fsS http://127.0.0.1:8083/ping 2>/dev/null)" && break
  sleep 1
done
if [[ "${response}" != "pong" ]]; then
  echo "::error::OCI smoke test failed; container logs follow"
  docker logs bumped-smoke || true
  docker rm -f bumped-smoke || true
  exit 1
fi
docker rm -f bumped-smoke
