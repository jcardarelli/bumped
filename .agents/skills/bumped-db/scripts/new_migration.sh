#!/usr/bin/env bash
# Scaffold the next sequential goose SQL migration in migrations/.
#
# Usage: new_migration.sh <description_with_underscores>
# Example: new_migration.sh add_phone_column  ->  migrations/00003_add_phone_column.sql
#
# SQL files are picked up automatically via //go:embed *.sql (migrations/embed.go).
# For conditional or backfill logic, write a Go migration instead
# (see migrations/00002_ensure_restaurant_detail_columns.go).
set -euo pipefail

name="${1:?usage: new_migration.sh <description_with_underscores>}"

if [[ ! "$name" =~ ^[a-z0-9_]+$ ]]; then
	echo "error: description must contain only lowercase letters, digits, and underscores" >&2
	exit 1
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
dir="$(cd "$script_dir/../../../.." && pwd)/migrations"

if [[ ! -d "$dir" ]]; then
	echo "error: migrations directory not found at $dir" >&2
	exit 1
fi

max=0
for f in "$dir"/[0-9]*_*.sql "$dir"/[0-9]*_*.go; do
	[[ -e "$f" ]] || continue
	base="$(basename "$f")"
	n=$((10#${base%%_*}))
	((n > max)) && max=$n
done

file="$dir/$(printf '%05d' $((max + 1)))_${name}.sql"
if [[ -e "$file" ]]; then
	echo "error: $file already exists" >&2
	exit 1
fi

cat >"$file" <<EOF
-- +goose Up
-- TODO: describe the change

-- +goose Down
-- TODO: reverse the change
EOF

echo "$file"