-- Damage map (#187): marks on a vehicle outline and the condition findings
-- they can point at.

-- name: CreateDamageMark :one
INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, note, fixed, finding_id, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetDamageMark :one
SELECT * FROM damage_marks WHERE id = ?;

-- name: UpdateDamageMark :one
UPDATE damage_marks
SET view = ?, pos_x = ?, pos_y = ?, kind = ?, note = ?, fixed = ?, finding_id = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteDamageMark :exec
DELETE FROM damage_marks WHERE id = ?;

-- name: ListDamageMarksForVehicle :many
-- A vehicle's marks, newest first.
SELECT * FROM damage_marks WHERE vehicle_id = ? ORDER BY created_at DESC, id DESC;

-- name: CountDamageMarksForVehicle :one
SELECT CAST(COUNT(*) AS INTEGER) FROM damage_marks WHERE vehicle_id = ?;

-- name: ListConditionFindingRefsForVehicle :many
-- Every finding of a vehicle's reports with its report and area, for the
-- finding picker and the marks' linked findings. The service puts areas in
-- display order.
SELECT f.id, a.report_id, r.report_date, r.title AS report_title, a.area, f.description, f.fixed,
       f.repair_log_id, f.sort_order
FROM condition_findings f
JOIN condition_report_areas a ON a.id = f.area_id
JOIN condition_reports r ON r.id = a.report_id
WHERE r.vehicle_id = ?
ORDER BY r.report_date DESC, r.id DESC, a.id, f.sort_order, f.id;

-- name: GetConditionFindingRef :one
-- One finding with its report, area and vehicle.
SELECT f.id, a.report_id, r.report_date, r.title AS report_title, a.area, f.description, f.fixed,
       f.repair_log_id, f.sort_order, r.vehicle_id
FROM condition_findings f
JOIN condition_report_areas a ON a.id = f.area_id
JOIN condition_reports r ON r.id = a.report_id
WHERE f.id = ?;
