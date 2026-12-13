-- Periodic technical inspections (#186): the per-vehicle switch, inspection
-- types, inspections, their defects and the repair projects made from them.

-- name: GetVehicleInspectionTracking :one
SELECT inspection_tracking FROM vehicles WHERE id = ?;

-- name: SetVehicleInspectionTracking :exec
UPDATE vehicles SET inspection_tracking = ?, updated_at = ? WHERE id = ?;

-- name: CreateInspectionType :one
INSERT INTO inspection_types (vehicle_id, name, interval_months, lead_days, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetInspectionType :one
SELECT * FROM inspection_types WHERE id = ?;

-- name: UpdateInspectionType :one
UPDATE inspection_types SET name = ?, interval_months = ?, lead_days = ?, updated_at = ? WHERE id = ?
RETURNING *;

-- name: DeleteInspectionType :exec
DELETE FROM inspection_types WHERE id = ?;

-- name: ListInspectionTypesForVehicle :many
SELECT * FROM inspection_types WHERE vehicle_id = ? ORDER BY name COLLATE NOCASE, id;

-- name: CreateInspection :one
INSERT INTO inspections (inspection_type_id, vehicle_id, inspection_date, odometer_km, result, next_due_date, notes,
                         created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetInspection :one
SELECT * FROM inspections WHERE id = ?;

-- name: UpdateInspection :one
UPDATE inspections
SET inspection_type_id = ?, inspection_date = ?, odometer_km = ?, result = ?, next_due_date = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteInspection :exec
DELETE FROM inspections WHERE id = ?;

-- name: ListInspectionsForVehicle :many
-- A vehicle's inspections of all types, newest first, with their type's name.
SELECT i.*, t.name AS inspection_type_name
FROM inspections i
JOIN inspection_types t ON t.id = i.inspection_type_id
WHERE i.vehicle_id = ?
ORDER BY i.inspection_date DESC, i.id DESC;

-- name: ListInspectionsForType :many
SELECT * FROM inspections WHERE inspection_type_id = ? ORDER BY inspection_date DESC, id DESC;

-- name: LatestInspectionForType :one
-- The inspection that decides the type's next due date and reminder.
SELECT * FROM inspections WHERE inspection_type_id = ? ORDER BY inspection_date DESC, id DESC LIMIT 1;

-- name: CreateInspectionDefect :one
INSERT INTO inspection_defects (inspection_id, description, sort_order)
VALUES (?, ?, ?)
RETURNING *;

-- name: GetInspectionDefect :one
SELECT * FROM inspection_defects WHERE id = ?;

-- name: GetInspectionDefectOwner :one
-- The inspection and vehicle a defect belongs to.
SELECT d.id, d.inspection_id, i.vehicle_id, i.inspection_type_id, i.inspection_date
FROM inspection_defects d
JOIN inspections i ON i.id = d.inspection_id
WHERE d.id = ?;

-- name: UpdateInspectionDefect :exec
UPDATE inspection_defects SET description = ?, sort_order = ? WHERE id = ?;

-- name: DeleteInspectionDefect :exec
DELETE FROM inspection_defects WHERE id = ?;

-- name: ListInspectionDefects :many
SELECT * FROM inspection_defects WHERE inspection_id = ? ORDER BY sort_order, id;

-- name: ListInspectionDefectsForVehicle :many
-- The defects of all of a vehicle's inspections, for the inspection list.
SELECT d.* FROM inspection_defects d
JOIN inspections i ON i.id = d.inspection_id
WHERE i.vehicle_id = ?
ORDER BY d.inspection_id, d.sort_order, d.id;

-- name: SetInspectionDefectRepair :exec
UPDATE inspection_defects SET repair_log_id = ? WHERE id = ?;

-- name: ListInspectionDefectsForRepair :many
-- The defects a repair project was made from, with their inspection (the repair's origin).
SELECT d.id, d.description, d.inspection_id, i.inspection_date, i.vehicle_id, t.name AS inspection_type_name
FROM inspection_defects d
JOIN inspections i ON i.id = d.inspection_id
JOIN inspection_types t ON t.id = i.inspection_type_id
WHERE d.repair_log_id = ?
ORDER BY d.id;

-- name: DeleteInspectionReading :exec
DELETE FROM odometer_readings WHERE inspection_id = ?;

-- name: LinkReadingToInspection :exec
UPDATE odometer_readings SET inspection_id = ? WHERE id = ?;
