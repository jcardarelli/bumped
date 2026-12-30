-- +goose Up
-- Semantic search vectors. embedding holds the vector packed as
-- little-endian float32s (see internal/embed.Pack); embedding_model records
-- which model produced it so rows can be detected and re-embedded after a
-- model swap. Both columns are machine-managed by the server's embedding
-- worker: they are not part of the Restaurant API contract and are written
-- outside the normal create/update flow.
ALTER TABLE restaurants ADD COLUMN embedding BLOB NOT NULL DEFAULT x'';
ALTER TABLE restaurants ADD COLUMN embedding_model TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE restaurants DROP COLUMN embedding;
ALTER TABLE restaurants DROP COLUMN embedding_model;
