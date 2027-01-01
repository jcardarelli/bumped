-- +goose Up
-- Add phone column to restaurants table.
ALTER TABLE restaurants ADD COLUMN phone TEXT NOT NULL DEFAULT '';

-- +goose Down
-- Remove phone column from restaurants table.
ALTER TABLE restaurants DROP COLUMN phone;
