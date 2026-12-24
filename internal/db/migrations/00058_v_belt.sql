-- +goose Up
-- The V-belt or serpentine belt becomes a built-in category (#254), sorted
-- right behind the timing belt. Custom categories for it stay as they are.
UPDATE service_categories
SET sort_order = sort_order + 1
WHERE sort_order > (SELECT sort_order FROM service_categories WHERE builtin_key = 'timing_belt_chain');

INSERT INTO service_categories (builtin_key, is_fluid, default_interval_km, default_interval_months, sort_order, vehicle_type)
SELECT 'v_belt', 0, 90000, 72, sort_order + 1, NULL
FROM service_categories WHERE builtin_key = 'timing_belt_chain';
