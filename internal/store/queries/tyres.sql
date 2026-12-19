-- Tyre and wheel sets, seasonal swaps, and tread depth measurements (#104).

-- name: CreateTyreSet :one
INSERT INTO tyre_sets (vehicle_id, name, season, brand, model, size_front, size_rear, dot_front, dot_rear,
                       wheel_details, storage_location, purchase_date, purchase_cost_cents, wheels_cost_cents, retired,
                       notes, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetTyreSet :one
SELECT * FROM tyre_sets WHERE id = ?;

-- name: UpdateTyreSet :one
UPDATE tyre_sets
SET name = ?, season = ?, brand = ?, model = ?, size_front = ?, size_rear = ?, dot_front = ?, dot_rear = ?,
    wheel_details = ?, storage_location = ?, purchase_date = ?, purchase_cost_cents = ?, wheels_cost_cents = ?,
    retired = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteTyreSet :exec
DELETE FROM tyre_sets WHERE id = ?;

-- name: ListTyreSetsForVehicle :many
SELECT * FROM tyre_sets WHERE vehicle_id = ? ORDER BY retired ASC, id DESC;

-- name: TyreSetCosts :many
-- Tyres and wheels costs per vehicle (vehicle_id 0 = all vehicles). Sets
-- without a purchase date are included only in open-ended (all-time) ranges.
WITH params AS (
    SELECT CAST(sqlc.arg(vehicle_id) AS INTEGER) AS vid,
           CAST(sqlc.arg(from_date) AS TEXT)     AS from_d,
           CAST(sqlc.arg(to_date) AS TEXT)       AS to_d
)
SELECT t.vehicle_id,
       CAST(COALESCE(SUM(COALESCE(t.purchase_cost_cents, 0) + COALESCE(t.wheels_cost_cents, 0)), 0) AS INTEGER) AS purchase_cents
FROM tyre_sets t, params p
WHERE (p.vid = 0 OR t.vehicle_id = p.vid)
  AND (t.purchase_cost_cents IS NOT NULL OR t.wheels_cost_cents IS NOT NULL)
  AND (
    (t.purchase_date IS NOT NULL
      AND (p.from_d = '' OR t.purchase_date >= p.from_d)
      AND (p.to_d = '' OR t.purchase_date <= p.to_d))
    OR (t.purchase_date IS NULL
      AND p.from_d IN ('', '0000-01-01')
      AND p.to_d IN ('', '9999-12-31'))
  )
GROUP BY t.vehicle_id;

-- name: CreateTyreSwap :one
INSERT INTO tyre_swaps (vehicle_id, mounted_set_id, unmounted_set_id, swapped_on, odometer_km,
                        hour_meter_id, hours_tenths, service_log_id, notes, created_by, created_at, updated_at, axle)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetTyreSwap :one
SELECT * FROM tyre_swaps WHERE id = ?;

-- name: UpdateTyreSwap :one
UPDATE tyre_swaps
SET mounted_set_id = ?, unmounted_set_id = ?, swapped_on = ?, odometer_km = ?,
    hour_meter_id = ?, hours_tenths = ?, service_log_id = ?, notes = ?, updated_at = ?, axle = ?
WHERE id = ?
RETURNING *;

-- name: DeleteTyreSwap :exec
DELETE FROM tyre_swaps WHERE id = ?;

-- name: DeleteOrphanTyreSwapsForVehicle :exec
DELETE FROM tyre_swaps WHERE vehicle_id = ? AND mounted_set_id IS NULL AND unmounted_set_id IS NULL;

-- name: ListTyreSwapsForVehicle :many
SELECT * FROM tyre_swaps WHERE vehicle_id = ? ORDER BY swapped_on DESC, id DESC;

-- name: ListTyreSwapsForVehicleAsc :many
SELECT * FROM tyre_swaps WHERE vehicle_id = ? ORDER BY swapped_on ASC, id ASC;

-- name: CreateTyreTreadMeasurement :one
INSERT INTO tyre_tread_measurements (tyre_set_id, measured_on, odometer_km, hour_meter_id, hours_tenths,
                                     front_left_mm, front_right_mm, rear_left_mm, rear_right_mm,
                                     front_mm, rear_mm, notes, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetTyreTreadMeasurement :one
SELECT * FROM tyre_tread_measurements WHERE id = ?;

-- name: UpdateTyreTreadMeasurement :one
UPDATE tyre_tread_measurements
SET measured_on = ?, odometer_km = ?, hour_meter_id = ?, hours_tenths = ?,
    front_left_mm = ?, front_right_mm = ?, rear_left_mm = ?, rear_right_mm = ?,
    front_mm = ?, rear_mm = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteTyreTreadMeasurement :exec
DELETE FROM tyre_tread_measurements WHERE id = ?;

-- name: ListTyreTreadForSet :many
SELECT * FROM tyre_tread_measurements WHERE tyre_set_id = ? ORDER BY measured_on DESC, id DESC;

-- name: ListTyreTreadForVehicle :many
SELECT m.*
FROM tyre_tread_measurements m
JOIN tyre_sets s ON s.id = m.tyre_set_id
WHERE s.vehicle_id = ?
ORDER BY m.tyre_set_id, m.measured_on DESC, m.id DESC;

-- name: GetTyreSpareWheel :one
SELECT * FROM tyre_spare_wheels WHERE vehicle_id = ?;

-- name: CreateTyreSpareWheel :one
INSERT INTO tyre_spare_wheels (vehicle_id, kind, brand, model, size, dot, tread_mm, wheel_type, wheel_size,
                               location, pressure_bar, max_speed_kmh, purchase_date, purchase_cost_cents,
                               last_checked_on, notes, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateTyreSpareWheel :one
UPDATE tyre_spare_wheels
SET kind = ?, brand = ?, model = ?, size = ?, dot = ?, tread_mm = ?, wheel_type = ?, wheel_size = ?,
    location = ?, pressure_bar = ?, max_speed_kmh = ?, purchase_date = ?, purchase_cost_cents = ?,
    last_checked_on = ?, notes = ?, updated_at = ?
WHERE vehicle_id = ?
RETURNING *;

-- name: DeleteTyreSpareWheel :execrows
DELETE FROM tyre_spare_wheels WHERE vehicle_id = ?;

-- name: TyreSpareWheelCosts :many
-- Spare wheel purchase costs per vehicle (#236), counted with tyres; same
-- date rule as TyreSetCosts (vehicle_id 0 = all vehicles).
WITH params AS (
    SELECT CAST(sqlc.arg(vehicle_id) AS INTEGER) AS vid,
           CAST(sqlc.arg(from_date) AS TEXT)     AS from_d,
           CAST(sqlc.arg(to_date) AS TEXT)       AS to_d
)
SELECT t.vehicle_id,
       CAST(COALESCE(SUM(t.purchase_cost_cents), 0) AS INTEGER) AS purchase_cents
FROM tyre_spare_wheels t, params p
WHERE (p.vid = 0 OR t.vehicle_id = p.vid)
  AND t.purchase_cost_cents IS NOT NULL
  AND (
    (t.purchase_date IS NOT NULL
      AND (p.from_d = '' OR t.purchase_date >= p.from_d)
      AND (p.to_d = '' OR t.purchase_date <= p.to_d))
    OR (t.purchase_date IS NULL
      AND p.from_d IN ('', '0000-01-01')
      AND p.to_d IN ('', '9999-12-31'))
  )
GROUP BY t.vehicle_id;
