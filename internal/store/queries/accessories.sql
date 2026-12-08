-- Accessories fitted to a vehicle (#56).

-- name: CreateAccessory :one
INSERT INTO accessories (vehicle_id, name, manufacturer, model, part_number, supplier, purchased_on, installed_on,
                         removed_on, warranty_until, installed_odometer_km, installed_hour_meter_id, installed_hours_tenths,
                         part_cost_cents, installation_cost_cents, notes, created_by, created_at, updated_at,
                         refund_cents, removed_odometer_km, removed_hour_meter_id, removed_hours_tenths)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetAccessory :one
SELECT * FROM accessories WHERE id = ?;

-- name: UpdateAccessory :one
UPDATE accessories
SET name = ?, manufacturer = ?, model = ?, part_number = ?, supplier = ?, purchased_on = ?, installed_on = ?,
    removed_on = ?, warranty_until = ?, installed_odometer_km = ?, installed_hour_meter_id = ?, installed_hours_tenths = ?,
    part_cost_cents = ?, installation_cost_cents = ?, notes = ?, updated_at = ?,
    refund_cents = ?, removed_odometer_km = ?, removed_hour_meter_id = ?, removed_hours_tenths = ?
WHERE id = ?
RETURNING *;

-- name: DeleteAccessory :exec
DELETE FROM accessories WHERE id = ?;

-- name: ListAccessoriesForVehicle :many
SELECT * FROM accessories WHERE vehicle_id = ? ORDER BY installed_on DESC, id DESC;

-- name: ListAccessories :many
-- Accessories across the garage (#120): vehicle_id 0 = all vehicles, scope
-- NULL = every vehicle, otherwise a JSON array of the visible vehicle IDs.
SELECT a.* FROM accessories a
WHERE (CAST(sqlc.arg(vehicle_id) AS INTEGER) = 0 OR a.vehicle_id = sqlc.arg(vehicle_id))
  AND (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR a.vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
ORDER BY a.installed_on DESC, a.id DESC;

-- name: AccessoryCosts :many
-- Part and installation costs per vehicle, dated by purchase or, without one,
-- installation (vehicle_id 0 = all vehicles).
SELECT vehicle_id,
       CAST(COALESCE(SUM(part_cost_cents), 0) AS INTEGER)         AS part_cents,
       CAST(COALESCE(SUM(installation_cost_cents), 0) AS INTEGER) AS installation_cents
FROM accessories
WHERE (CAST(sqlc.arg(vehicle_id) AS INTEGER) = 0 OR vehicle_id = sqlc.arg(vehicle_id))
  AND COALESCE(purchased_on, installed_on) >= CAST(sqlc.arg(from_date) AS TEXT)
  AND COALESCE(purchased_on, installed_on) <= CAST(sqlc.arg(to_date) AS TEXT)
GROUP BY vehicle_id;

-- name: AccessoryRefunds :many
-- What was received back for accessories removed in the period (#79).
SELECT vehicle_id, CAST(COALESCE(SUM(refund_cents), 0) AS INTEGER) AS refund_cents
FROM accessories
WHERE (CAST(sqlc.arg(vehicle_id) AS INTEGER) = 0 OR vehicle_id = sqlc.arg(vehicle_id))
  AND refund_cents IS NOT NULL
  AND removed_on >= CAST(sqlc.arg(from_date) AS TEXT)
  AND removed_on <= CAST(sqlc.arg(to_date) AS TEXT)
GROUP BY vehicle_id;
