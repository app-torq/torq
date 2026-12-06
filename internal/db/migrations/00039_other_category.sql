-- +goose Up
-- Built-in fallback category for imports when a user lacks categories.manage
-- (#103) and for unmapped maintenance items.
INSERT INTO service_categories (builtin_key, is_fluid, default_interval_km, default_interval_months, sort_order, vehicle_type)
VALUES ('other', 0, NULL, NULL, (SELECT COALESCE(MAX(sort_order), 0) + 1 FROM service_categories), NULL);
