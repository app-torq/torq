-- +goose Up
-- Named service items (#227): an entry may hold several items of one
-- category (oil, oil filter, drain plug gasket), told apart by an optional
-- name. Uniqueness of category, name and axle within an entry is enforced in
-- the domain layer, so the unique index from 00041 goes.
ALTER TABLE service_log_items ADD COLUMN name TEXT NOT NULL DEFAULT '';

DROP INDEX service_log_items_unique;
