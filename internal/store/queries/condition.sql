-- Condition reports (#186): reports per vehicle, their six areas, findings
-- per area and the repair projects made from findings.

-- name: CreateConditionReport :one
INSERT INTO condition_reports (vehicle_id, report_date, odometer_km, title, notes,
                               tread_front_left_mm, tread_front_right_mm, tread_rear_left_mm, tread_rear_right_mm,
                               tread_front_mm, tread_rear_mm, pad_front_mm, pad_rear_mm, disc_front_mm, disc_rear_mm,
                               created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetConditionReport :one
SELECT * FROM condition_reports WHERE id = ?;

-- name: UpdateConditionReport :one
UPDATE condition_reports
SET report_date = ?, odometer_km = ?, title = ?, notes = ?,
    tread_front_left_mm = ?, tread_front_right_mm = ?, tread_rear_left_mm = ?, tread_rear_right_mm = ?,
    tread_front_mm = ?, tread_rear_mm = ?, pad_front_mm = ?, pad_rear_mm = ?, disc_front_mm = ?, disc_rear_mm = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteConditionReport :exec
DELETE FROM condition_reports WHERE id = ?;

-- name: ListConditionReportsForVehicle :many
-- A vehicle's reports, newest first.
SELECT * FROM condition_reports WHERE vehicle_id = ? ORDER BY report_date DESC, id DESC;

-- name: CreateConditionReportArea :one
INSERT INTO condition_report_areas (report_id, area, rating, note)
VALUES (?, ?, ?, ?)
RETURNING *;

-- name: GetConditionReportArea :one
SELECT * FROM condition_report_areas WHERE id = ?;

-- name: GetConditionReportAreaByCode :one
SELECT * FROM condition_report_areas WHERE report_id = ? AND area = ?;

-- name: UpdateConditionReportArea :exec
UPDATE condition_report_areas SET rating = ?, note = ? WHERE id = ?;

-- name: ListConditionReportAreas :many
-- A report's areas in the order they were created (the fixed area order).
SELECT * FROM condition_report_areas WHERE report_id = ? ORDER BY id;

-- name: ListConditionReportAreasForVehicle :many
-- The areas of all of a vehicle's reports, for the report list.
SELECT a.* FROM condition_report_areas a
JOIN condition_reports r ON r.id = a.report_id
WHERE r.vehicle_id = ?
ORDER BY a.report_id, a.id;

-- name: CreateConditionFinding :one
INSERT INTO condition_findings (area_id, description, fixed, sort_order, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: NextConditionFindingSortOrder :one
-- Findings are appended to their area.
SELECT CAST(COALESCE(MAX(sort_order), 0) + 1 AS INTEGER) FROM condition_findings WHERE area_id = ?;

-- name: GetConditionFinding :one
SELECT * FROM condition_findings WHERE id = ?;

-- name: GetConditionFindingOwner :one
-- The area, report and vehicle a finding belongs to.
SELECT f.id, f.area_id, a.area, a.report_id, r.vehicle_id, r.report_date
FROM condition_findings f
JOIN condition_report_areas a ON a.id = f.area_id
JOIN condition_reports r ON r.id = a.report_id
WHERE f.id = ?;

-- name: UpdateConditionFinding :one
UPDATE condition_findings SET description = ?, fixed = ?, updated_at = ? WHERE id = ?
RETURNING *;

-- name: DeleteConditionFinding :exec
DELETE FROM condition_findings WHERE id = ?;

-- name: ListConditionFindingsForArea :many
SELECT * FROM condition_findings WHERE area_id = ? ORDER BY sort_order, id;

-- name: ListConditionFindingsForReport :many
-- A report's findings with their area code, in area and append order.
SELECT f.*, a.area FROM condition_findings f
JOIN condition_report_areas a ON a.id = f.area_id
WHERE a.report_id = ?
ORDER BY a.id, f.sort_order, f.id;

-- name: ConditionFindingCountsForVehicle :many
-- Findings and open (not fixed) findings per report of a vehicle.
SELECT a.report_id,
       CAST(COUNT(f.id) AS INTEGER)                        AS findings,
       CAST(COALESCE(SUM(f.fixed = 0), 0) AS INTEGER)      AS open_findings
FROM condition_findings f
JOIN condition_report_areas a ON a.id = f.area_id
JOIN condition_reports r ON r.id = a.report_id
WHERE r.vehicle_id = ?
GROUP BY a.report_id;

-- name: SetConditionFindingRepair :exec
UPDATE condition_findings SET repair_log_id = ?, updated_at = ? WHERE id = ?;

-- name: ListConditionFindingsForRepair :many
-- The findings a repair project was made from, with their report (the repair's origin).
SELECT f.id, f.description, a.area, a.report_id, r.report_date, r.vehicle_id
FROM condition_findings f
JOIN condition_report_areas a ON a.id = f.area_id
JOIN condition_reports r ON r.id = a.report_id
WHERE f.repair_log_id = ?
ORDER BY f.id;

-- name: DeleteConditionReportReading :exec
DELETE FROM odometer_readings WHERE condition_report_id = ?;

-- name: LinkReadingToConditionReport :exec
UPDATE odometer_readings SET condition_report_id = ? WHERE id = ?;
