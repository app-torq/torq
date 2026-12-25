-- name: CreateVehicle :one
INSERT INTO vehicles (make, model, chassis_code, model_year, engine_code, vin, license_plate,
                      hsn, tsn, displacement_cc, power_kw, power_w, fuel_type, odometer_unit,
                      displacement_unit, power_unit, has_odometer, current_odometer_km, vehicle_type, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetVehicle :one
SELECT * FROM vehicles WHERE id = ?;

-- name: ListVehicles :many
-- mode: 0 = active only, 1 = archived only, 2 = all
SELECT * FROM vehicles
WHERE CASE CAST(sqlc.arg(mode) AS INTEGER)
          WHEN 0 THEN archived_at IS NULL
          WHEN 1 THEN archived_at IS NOT NULL
          ELSE 1 END
  AND (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
ORDER BY archived_at IS NOT NULL, make COLLATE NOCASE, model COLLATE NOCASE, id;

-- name: UpdateVehicleProfile :one
UPDATE vehicles
SET make = ?, model = ?, chassis_code = ?, model_year = ?, engine_code = ?, vin = ?, license_plate = ?,
    hsn = ?, tsn = ?, displacement_cc = ?, power_kw = ?, power_w = ?, fuel_type = ?, odometer_unit = ?,
    displacement_unit = ?, power_unit = ?, has_odometer = ?, vehicle_type = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: SetVehicleArchived :one
UPDATE vehicles SET archived_at = ?, updated_at = ? WHERE id = ? RETURNING *;

-- name: SetVehicleSale :one
-- Marks the vehicle as sold (#188) and archives it unless it already is.
UPDATE vehicles
SET sold_on = ?, sold_odometer_km = ?, sale_price_cents = ?,
    archived_at = COALESCE(archived_at, sqlc.arg(now)), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ClearVehicleSale :exec
-- Restoring a vehicle from the archive clears its sale (#188).
UPDATE vehicles SET sold_on = NULL, sold_odometer_km = NULL, sale_price_cents = NULL WHERE id = ?;

-- name: DeleteVehicle :exec
DELETE FROM vehicles WHERE id = ?;

-- name: SetCurrentOdometer :exec
UPDATE vehicles SET current_odometer_km = ?, updated_at = ? WHERE id = ?;

-- name: InsertOdometerReading :one
INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, source, created_at, note)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: ListOdometerReadings :many
-- Deleted readings only with include_deleted (mark_reading_corrections, #80).
-- The previous value is the next older live reading's, whatever the filter and
-- page; deleted readings have none (#262).
SELECT r.id, r.vehicle_id, r.reading_date, r.odometer_km, r.source, r.created_at, r.service_log_id, r.repair_log_id,
       r.original_odometer_km, r.original_reading_date, r.corrected_at, r.deleted_at, r.note, r.fuel_fill_up_id,
       r.condition_report_id, r.inspection_id,
       p.odometer_km AS previous_odometer_km
FROM odometer_readings r
LEFT JOIN odometer_readings p ON p.id = (
    SELECT o.id FROM odometer_readings o
    WHERE o.vehicle_id = r.vehicle_id AND o.deleted_at IS NULL AND r.deleted_at IS NULL
      AND (o.reading_date, o.odometer_km, o.id) < (r.reading_date, r.odometer_km, r.id)
    ORDER BY o.reading_date DESC, o.odometer_km DESC, o.id DESC
    LIMIT 1
)
WHERE r.vehicle_id = sqlc.arg(vehicle_id)
  AND (r.deleted_at IS NULL OR CAST(sqlc.arg(include_deleted) AS INTEGER) = 1)
  AND (sqlc.narg(from_date) IS NULL OR r.reading_date >= sqlc.narg(from_date))
  AND (sqlc.narg(to_date) IS NULL OR r.reading_date <= sqlc.narg(to_date))
ORDER BY r.reading_date DESC, r.odometer_km DESC, r.id DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountOdometerReadings :one
SELECT COUNT(*) FROM odometer_readings
WHERE vehicle_id = sqlc.arg(vehicle_id)
  AND (deleted_at IS NULL OR CAST(sqlc.arg(include_deleted) AS INTEGER) = 1)
  AND (sqlc.narg(from_date) IS NULL OR reading_date >= sqlc.narg(from_date))
  AND (sqlc.narg(to_date) IS NULL OR reading_date <= sqlc.narg(to_date));

-- name: GetOdometerReading :one
SELECT * FROM odometer_readings WHERE id = ? AND vehicle_id = ? AND deleted_at IS NULL;

-- name: CorrectOdometerReading :exec
-- The first correction keeps the original value and date (#80).
UPDATE odometer_readings
SET original_odometer_km  = COALESCE(original_odometer_km, odometer_km),
    original_reading_date = COALESCE(original_reading_date, reading_date),
    odometer_km = sqlc.arg(odometer_km), reading_date = sqlc.arg(reading_date), corrected_at = sqlc.arg(corrected_at),
    note = sqlc.arg(note)
WHERE id = sqlc.arg(id);

-- name: SoftDeleteOdometerReading :exec
UPDATE odometer_readings SET deleted_at = ? WHERE id = ?;

-- name: ListLiveOdometerReadings :many
-- A vehicle's readings that count, newest first (history order).
SELECT id, reading_date, odometer_km, source FROM odometer_readings
WHERE vehicle_id = ? AND deleted_at IS NULL
ORDER BY reading_date DESC, odometer_km DESC, id DESC;

-- name: CreateVehicleSpecs :exec
INSERT INTO vehicle_specs (vehicle_id, updated_at) VALUES (?, ?);

-- name: GetVehicleSpecs :one
SELECT * FROM vehicle_specs WHERE vehicle_id = ?;

-- name: UpdateVehicleSpecs :one
UPDATE vehicle_specs
SET engine_oil_viscosity = ?, engine_oil_spec = ?, engine_oil_capacity_ml = ?,
    transmission_fluid_spec = ?, transmission_fluid_capacity_ml = ?,
    differential_fluid_spec = ?, differential_fluid_capacity_ml = ?,
    brake_fluid_spec = ?, brake_fluid_capacity_ml = ?,
    coolant_spec = ?, coolant_capacity_ml = ?,
    wheel_lug_torque_nm = ?, tire_pressure_front_bar = ?, tire_pressure_rear_bar = ?,
    tire_pressure_front_max_bar = ?, tire_pressure_rear_max_bar = ?, specs_meta = ?,
    updated_at = ?
WHERE vehicle_id = ?
RETURNING *;

-- name: UpdateMotorcycleSpecs :one
-- Only run when a request carries the motorcycle fields, so clients that
-- don't know them never clear them.
UPDATE vehicle_specs
SET final_drive = ?, sprocket_front_teeth = ?, sprocket_rear_teeth = ?, chain_size = ?, chain_links = ?,
    fork_oil_spec = ?, fork_oil_capacity_ml = ?,
    valve_clearance_intake_min_mm = ?, valve_clearance_intake_max_mm = ?,
    valve_clearance_exhaust_min_mm = ?, valve_clearance_exhaust_max_mm = ?
WHERE vehicle_id = ?
RETURNING *;

-- name: UpdatePartsSpecs :one
-- Only run when a request carries the parts fields (see UpdateMotorcycleSpecs).
UPDATE vehicle_specs
SET tire_size_front = ?, tire_size_rear = ?, spark_plug_type = ?, spark_plug_gap_min_mm = ?,
    spark_plug_gap_max_mm = ?, spark_plug_count = ?, oil_filter_part_number = ?
WHERE vehicle_id = ?
RETURNING *;

-- name: UpdateSuspensionSpecs :one
-- Only run when a request carries the suspension fields.
UPDATE vehicle_specs
SET preload_front = ?, preload_rear = ?, compression_front_clicks = ?, compression_rear_clicks = ?,
    rebound_front_clicks = ?, rebound_rear_clicks = ?, sag_front_mm = ?, sag_rear_mm = ?
WHERE vehicle_id = ?
RETURNING *;

-- name: ListSpecEntries :many
SELECT * FROM vehicle_spec_entries WHERE vehicle_id = ? ORDER BY sort_order, id;

-- name: GetSpecEntry :one
SELECT * FROM vehicle_spec_entries WHERE id = ?;

-- name: CreateSpecEntry :one
INSERT INTO vehicle_spec_entries (vehicle_id, label, value, sort_order, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateSpecEntry :one
UPDATE vehicle_spec_entries SET label = ?, value = ?, updated_at = ? WHERE id = ? RETURNING *;

-- name: DeleteSpecEntry :exec
DELETE FROM vehicle_spec_entries WHERE id = ?;

-- name: SetSpecEntryOrder :exec
UPDATE vehicle_spec_entries SET sort_order = ? WHERE id = ? AND vehicle_id = ?;

-- name: MaxSpecEntryOrder :one
SELECT CAST(COALESCE(MAX(sort_order), 0) AS INTEGER) FROM vehicle_spec_entries WHERE vehicle_id = ?;

-- name: SetOdometerReadingNote :exec
-- A note alone doesn't count as a correction (#80).
UPDATE odometer_readings SET note = ? WHERE id = ?;
