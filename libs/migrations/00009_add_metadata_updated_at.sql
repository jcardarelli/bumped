-- +goose Up
-- Track when a metadata row was last upserted, not only when it was first
-- created. Coverage and gaps (store.Coverage/store.Gaps) derive a
-- restaurant's metadata last-collected time from updated_at, so refreshing
-- an existing key counts as collecting again and rotates the restaurant
-- off the head of the metadata gaps ranking. Without this column a
-- re-upsert left created_at untouched and the restaurant looked forever
-- stale no matter how often its metadata was refreshed.
--
-- SQLite cannot ADD COLUMN with a non-constant default such as
-- CURRENT_TIMESTAMP, so existing rows start from '' and are backfilled
-- from created_at below; the one insert path (store.upsertMetadata) sets
-- updated_at explicitly on every insert and update.
ALTER TABLE restaurant_metadata ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';
UPDATE restaurant_metadata SET updated_at = created_at WHERE updated_at = '';

-- +goose Down
ALTER TABLE restaurant_metadata DROP COLUMN updated_at;
