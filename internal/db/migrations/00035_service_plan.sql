-- +goose Up
-- Motorcycles, second iteration (#28): a service plan per vehicle, tyre,
-- spark plug, oil filter and suspension spec fields, a small-length unit
-- preference and three built-in service categories.

-- The intervals from the owner's manual, one row per vehicle and category.
-- The note is length-checked in Go.
CREATE TABLE service_plan_items (
    id                  INTEGER PRIMARY KEY,
    vehicle_id          INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    service_category_id INTEGER NOT NULL REFERENCES service_categories (id) ON DELETE RESTRICT,
    interval_km         INTEGER CHECK (interval_km BETWEEN 1 AND 1000000),
    interval_months     INTEGER CHECK (interval_months BETWEEN 1 AND 240),
    interval_hours      INTEGER CHECK (interval_hours BETWEEN 1 AND 100000),
    note                TEXT    NOT NULL DEFAULT '',
    sort_order          INTEGER NOT NULL,
    created_at          TEXT    NOT NULL,
    updated_at          TEXT    NOT NULL,
    UNIQUE (vehicle_id, service_category_id),
    CHECK (interval_km IS NOT NULL OR interval_months IS NOT NULL OR interval_hours IS NOT NULL)
);
CREATE INDEX service_plan_items_vehicle ON service_plan_items (vehicle_id, sort_order);

-- Parts for every vehicle type. Texts are length-checked in Go; the gap's
-- max needs the min (checked in Go).
ALTER TABLE vehicle_specs ADD COLUMN tire_size_front TEXT NOT NULL DEFAULT '';
ALTER TABLE vehicle_specs ADD COLUMN tire_size_rear TEXT NOT NULL DEFAULT '';
ALTER TABLE vehicle_specs ADD COLUMN spark_plug_type TEXT NOT NULL DEFAULT '';
ALTER TABLE vehicle_specs ADD COLUMN spark_plug_gap_min_mm REAL CHECK (spark_plug_gap_min_mm > 0 AND spark_plug_gap_min_mm <= 3);
ALTER TABLE vehicle_specs ADD COLUMN spark_plug_gap_max_mm REAL CHECK (spark_plug_gap_max_mm > 0 AND spark_plug_gap_max_mm <= 3);
ALTER TABLE vehicle_specs ADD COLUMN spark_plug_count INTEGER CHECK (spark_plug_count BETWEEN 1 AND 24);
ALTER TABLE vehicle_specs ADD COLUMN oil_filter_part_number TEXT NOT NULL DEFAULT '';

-- Suspension setup, shown for motorcycles and stored for every type.
ALTER TABLE vehicle_specs ADD COLUMN preload_front TEXT NOT NULL DEFAULT '';
ALTER TABLE vehicle_specs ADD COLUMN preload_rear TEXT NOT NULL DEFAULT '';
ALTER TABLE vehicle_specs ADD COLUMN compression_front_clicks INTEGER CHECK (compression_front_clicks BETWEEN 0 AND 60);
ALTER TABLE vehicle_specs ADD COLUMN compression_rear_clicks INTEGER CHECK (compression_rear_clicks BETWEEN 0 AND 60);
ALTER TABLE vehicle_specs ADD COLUMN rebound_front_clicks INTEGER CHECK (rebound_front_clicks BETWEEN 0 AND 60);
ALTER TABLE vehicle_specs ADD COLUMN rebound_rear_clicks INTEGER CHECK (rebound_rear_clicks BETWEEN 0 AND 60);
ALTER TABLE vehicle_specs ADD COLUMN sag_front_mm REAL CHECK (sag_front_mm > 0 AND sag_front_mm <= 200);
ALTER TABLE vehicle_specs ADD COLUMN sag_rear_mm REAL CHECK (sag_rear_mm > 0 AND sag_rear_mm <= 200);

-- Small lengths (valve clearance, spark plug gap, sag) in mm or inches.
ALTER TABLE users ADD COLUMN length_unit TEXT NOT NULL DEFAULT 'mm' CHECK (length_unit IN ('mm', 'in'));
ALTER TABLE instance_settings ADD COLUMN default_length_unit TEXT NOT NULL DEFAULT 'mm' CHECK (default_length_unit IN ('mm', 'in'));

INSERT INTO service_categories (builtin_key, is_fluid, default_interval_km, default_interval_months, sort_order, vehicle_type)
SELECT k, 0, km, mo, (SELECT MAX(sort_order) FROM service_categories) + n, vt
FROM (SELECT 'fork_service' AS k, 30000 AS km, NULL AS mo, 1 AS n, 'motorcycle' AS vt
      UNION ALL SELECT 'rear_shock_service', 30000, NULL, 2, 'motorcycle'
      UNION ALL SELECT 'tyres', NULL, 72, 3, NULL);
