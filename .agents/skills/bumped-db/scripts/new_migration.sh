#!/bin/bash
#
# Scaffold the next sequential goose SQL migration in libs/migrations/.
#
# Usage: new_migration.sh <description_with_underscores>
# Example: new_migration.sh add_phone_column
#   creates libs/migrations/00003_add_phone_column.sql
#
# SQL files are embedded automatically via //go:embed *.sql
# (libs/migrations/embed.go). For conditional or backfill logic, write a Go
# migration instead; see libs/migrations/00002_ensure_restaurant_detail_columns.go.

set -euo pipefail

if (( $# < 1 )); then
  echo "usage: ${0##*/} <description_with_underscores>" >&2
  exit 1
fi

name="$1"
if [[ ! "${name}" =~ ^[a-z0-9_]+$ ]]; then
  echo "error: description must match ^[a-z0-9_]+$" >&2
  exit 1
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
migrations="$(cd "${script_dir}/../../../.." && pwd)/libs/migrations"
if [[ ! -d "${migrations}" ]]; then
  echo "error: migrations directory not found at ${migrations}" >&2
  exit 1
fi

max=0
for path in "${migrations}"/[0-9]*_*.sql "${migrations}"/[0-9]*_*.go; do
  [[ -e "${path}" ]] || continue
  base="${path##*/}"
  num=$((10#${base%%_*}))
  if (( num > max )); then
    max="${num}"
  fi
done

file="${migrations}/$(printf '%05d' "$(( max + 1 ))")_${name}.sql"
if [[ -e "${file}" ]]; then
  echo "error: ${file} already exists" >&2
  exit 1
fi

cat >"${file}" <<EOF
-- +goose Up
-- TODO: describe the change

-- +goose Down
-- TODO: reverse the change
EOF

echo "${file}"