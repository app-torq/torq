-- Fuel fill-ups and the per-vehicle fuel logging switch (#184).

-- name: CreateFuelFillUp :one
INSERT INTO fuel_fill_ups (vehicle_id, fill_date, odometer_km, volume_ml, price_per_l_cents, total_cost_cents,
                           full_tank, missed_previous, notes, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetFuelFillUp :one
SELECT * FROM fuel_fill_ups WHERE id = ?;

-- name: UpdateFuelFillUp :one
UPDATE fuel_fill_ups
SET fill_date = ?, odometer_km = ?, volume_ml = ?, price_per_l_cents = ?, total_cost_cents = ?,
    full_tank = ?, missed_previous = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteFuelFillUp :exec
DELETE FROM fuel_fill_ups WHERE id = ?;

-- name: ListFuelFillUpsForVehicle :many
-- A vehicle's fill-ups, newest first; economy is computed from all of them.
SELECT * FROM fuel_fill_ups WHERE vehicle_id = ? ORDER BY fill_date DESC, id DESC;

-- name: FuelCosts :many
-- Fill-up costs per vehicle by fill date (vehicle_id 0 = all vehicles).
SELECT vehicle_id,
       CAST(COALESCE(SUM(total_cost_cents), 0) AS INTEGER) AS fuel_cents
FROM fuel_fill_ups
WHERE (CAST(sqlc.arg(vehicle_id) AS INTEGER) = 0 OR vehicle_id = sqlc.arg(vehicle_id))
  AND total_cost_cents IS NOT NULL
  AND fill_date >= CAST(sqlc.arg(from_date) AS TEXT)
  AND fill_date <= CAST(sqlc.arg(to_date) AS TEXT)
GROUP BY vehicle_id;

-- name: DeleteFuelFillUpReading :exec
DELETE FROM odometer_readings WHERE fuel_fill_up_id = ?;

-- name: LinkReadingToFuelFillUp :exec
UPDATE odometer_readings SET fuel_fill_up_id = ? WHERE id = ?;

-- name: SetVehicleFuelLogging :exec
UPDATE vehicles SET fuel_logging = ?, updated_at = ? WHERE id = ?;
