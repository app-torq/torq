-- +goose Up
-- Brake pads and rotors become two built-in categories (#211). They sort
-- where the combined one sits, which is archived: logged items keep it so the
-- history stays accurate, reminders and service plan items move to brake pads.
UPDATE service_categories
SET sort_order = sort_order + 2
WHERE sort_order > (SELECT sort_order FROM service_categories WHERE builtin_key = 'brake_pads_rotors');

INSERT INTO service_categories (builtin_key, is_fluid, default_interval_km, default_interval_months, sort_order, vehicle_type)
SELECT k, 0, NULL, NULL, (SELECT sort_order FROM service_categories WHERE builtin_key = 'brake_pads_rotors') + n, NULL
FROM (SELECT 'brake_pads' AS k, 1 AS n UNION ALL SELECT 'brake_rotors', 2);

UPDATE reminders
SET service_category_id = (SELECT id FROM service_categories WHERE builtin_key = 'brake_pads')
WHERE service_category_id = (SELECT id FROM service_categories WHERE builtin_key = 'brake_pads_rotors');

UPDATE service_plan_items
SET service_category_id = (SELECT id FROM service_categories WHERE builtin_key = 'brake_pads')
WHERE service_category_id = (SELECT id FROM service_categories WHERE builtin_key = 'brake_pads_rotors');

UPDATE service_categories
SET archived_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
WHERE builtin_key = 'brake_pads_rotors' AND archived_at IS NULL;
