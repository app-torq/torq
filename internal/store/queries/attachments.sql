-- name: CreateAttachment :one
INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
                         repair_log_id, spec_entry_id, accessory_id, tyre_set_id, work_log_entry_id, caption, uploaded_by,
                         created_at, condition_area_id, condition_finding_id, inspection_id, photo_phase, damage_mark_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetAttachment :one
SELECT * FROM attachments WHERE id = ?;

-- name: ListAttachmentsForServiceLog :many
SELECT * FROM attachments WHERE service_log_id = ? ORDER BY id;

-- name: ListAttachmentsForRepair :many
SELECT * FROM attachments WHERE repair_log_id = ? ORDER BY id;

-- name: ListAttachmentsForSpecEntry :many
SELECT * FROM attachments WHERE spec_entry_id = ? ORDER BY id;

-- name: ListAttachmentsForAccessory :many
SELECT * FROM attachments WHERE accessory_id = ? ORDER BY id;

-- name: ListAttachmentsForTyreSet :many
SELECT * FROM attachments WHERE tyre_set_id = ? ORDER BY id;

-- name: ListAttachmentsForConditionArea :many
SELECT * FROM attachments WHERE condition_area_id = ? ORDER BY id;

-- name: ListAttachmentsForConditionFinding :many
SELECT * FROM attachments WHERE condition_finding_id = ? ORDER BY id;

-- name: ListAttachmentsForConditionReport :many
-- The photos of a report's areas and findings.
SELECT * FROM attachments
WHERE condition_area_id IN (SELECT ra.id FROM condition_report_areas ra WHERE ra.report_id = sqlc.arg(report_id))
   OR condition_finding_id IN (SELECT f.id FROM condition_findings f
                               JOIN condition_report_areas a ON a.id = f.area_id
                               WHERE a.report_id = sqlc.arg(report_id))
ORDER BY id;

-- name: ListAttachmentsForInspection :many
SELECT * FROM attachments WHERE inspection_id = ? ORDER BY id;

-- name: ListInspectionAttachmentsForVehicle :many
-- The files of all of a vehicle's inspections, for the inspection list.
SELECT a.* FROM attachments a
JOIN inspections i ON i.id = a.inspection_id
WHERE i.vehicle_id = ?
ORDER BY a.id;

-- name: ListAttachmentsForDamageMark :many
SELECT * FROM attachments WHERE damage_mark_id = ? ORDER BY id;

-- name: ListDamageMarkAttachmentsForVehicle :many
-- The photos of all of a vehicle's damage marks, for the damage map.
SELECT a.* FROM attachments a
JOIN damage_marks m ON m.id = a.damage_mark_id
WHERE m.vehicle_id = ?
ORDER BY a.id;

-- name: GetVehicleAvatar :one
SELECT * FROM attachments WHERE vehicle_id = ? AND purpose = 'avatar';

-- name: ListVehicleAvatars :many
SELECT id, vehicle_id FROM attachments WHERE purpose = 'avatar';

-- name: DeleteAttachment :exec
DELETE FROM attachments WHERE id = ?;

-- name: UpdateAttachmentCaption :one
UPDATE attachments SET caption = ? WHERE id = ? RETURNING *;

-- name: UpdateAttachmentPhase :one
-- Only finding photos have a phase (before/after).
UPDATE attachments SET photo_phase = ? WHERE id = ? AND condition_finding_id IS NOT NULL RETURNING *;

-- name: ListStorageKeys :many
SELECT storage_key FROM attachments;

-- name: StorageKeysForServiceLog :many
SELECT storage_key FROM attachments WHERE service_log_id = ?;

-- name: StorageKeysForRepair :many
SELECT storage_key FROM attachments WHERE repair_log_id = ?;

-- name: StorageKeysForSpecEntry :many
SELECT storage_key FROM attachments WHERE spec_entry_id = ?;

-- name: StorageKeysForAccessory :many
SELECT storage_key FROM attachments WHERE accessory_id = ?;

-- name: StorageKeysForTyreSet :many
SELECT storage_key FROM attachments WHERE tyre_set_id = ?;

-- name: StorageKeysForConditionReport :many
SELECT storage_key FROM attachments
WHERE condition_area_id IN (SELECT ra.id FROM condition_report_areas ra WHERE ra.report_id = sqlc.arg(report_id))
   OR condition_finding_id IN (SELECT f.id FROM condition_findings f
                               JOIN condition_report_areas a ON a.id = f.area_id
                               WHERE a.report_id = sqlc.arg(report_id));

-- name: StorageKeysForConditionFinding :many
SELECT storage_key FROM attachments WHERE condition_finding_id = ?;

-- name: StorageKeysForInspection :many
SELECT storage_key FROM attachments WHERE inspection_id = ?;

-- name: StorageKeysForInspectionType :many
SELECT storage_key FROM attachments
WHERE inspection_id IN (SELECT id FROM inspections WHERE inspection_type_id = ?);

-- name: StorageKeysForDamageMark :many
SELECT storage_key FROM attachments WHERE damage_mark_id = ?;

-- name: StorageKeysForVehicle :many
SELECT a.storage_key FROM attachments a
WHERE a.vehicle_id = sqlc.arg(vehicle_id)
   OR a.service_log_id IN (SELECT id FROM service_logs WHERE vehicle_id = sqlc.arg(vehicle_id))
   OR a.repair_log_id IN (SELECT id FROM repair_logs WHERE vehicle_id = sqlc.arg(vehicle_id))
   OR a.spec_entry_id IN (SELECT id FROM vehicle_spec_entries WHERE vehicle_id = sqlc.arg(vehicle_id))
   OR a.accessory_id IN (SELECT id FROM accessories WHERE vehicle_id = sqlc.arg(vehicle_id))
   OR a.tyre_set_id IN (SELECT id FROM tyre_sets WHERE vehicle_id = sqlc.arg(vehicle_id))
   OR a.condition_area_id IN (SELECT ca.id FROM condition_report_areas ca
                              JOIN condition_reports cr ON cr.id = ca.report_id
                              WHERE cr.vehicle_id = sqlc.arg(vehicle_id))
   OR a.condition_finding_id IN (SELECT cf.id FROM condition_findings cf
                                 JOIN condition_report_areas ca ON ca.id = cf.area_id
                                 JOIN condition_reports cr ON cr.id = ca.report_id
                                 WHERE cr.vehicle_id = sqlc.arg(vehicle_id))
   OR a.inspection_id IN (SELECT id FROM inspections WHERE vehicle_id = sqlc.arg(vehicle_id))
   OR a.damage_mark_id IN (SELECT id FROM damage_marks WHERE vehicle_id = sqlc.arg(vehicle_id));

-- name: GetAttachmentVehicle :one
-- The vehicle an attachment belongs to, through whatever owns it (0 if none).
SELECT a.vehicle_id AS avatar_vehicle_id, a.service_log_id, a.repair_log_id, a.spec_entry_id, a.accessory_id,
       a.tyre_set_id, a.condition_area_id, a.condition_finding_id, a.inspection_id, a.damage_mark_id,
       CAST(COALESCE(a.vehicle_id, sl.vehicle_id, rl.vehicle_id, se.vehicle_id, ac.vehicle_id, ts.vehicle_id,
                     car.vehicle_id, cfr.vehicle_id, ins.vehicle_id, dm.vehicle_id, 0) AS INTEGER) AS owner_vehicle_id
FROM attachments a
LEFT JOIN service_logs sl ON sl.id = a.service_log_id
LEFT JOIN repair_logs rl ON rl.id = a.repair_log_id
LEFT JOIN vehicle_spec_entries se ON se.id = a.spec_entry_id
LEFT JOIN accessories ac ON ac.id = a.accessory_id
LEFT JOIN tyre_sets ts ON ts.id = a.tyre_set_id
LEFT JOIN condition_report_areas caa ON caa.id = a.condition_area_id
LEFT JOIN condition_reports car ON car.id = caa.report_id
LEFT JOIN condition_findings cf ON cf.id = a.condition_finding_id
LEFT JOIN condition_report_areas cfa ON cfa.id = cf.area_id
LEFT JOIN condition_reports cfr ON cfr.id = cfa.report_id
LEFT JOIN inspections ins ON ins.id = a.inspection_id
LEFT JOIN damage_marks dm ON dm.id = a.damage_mark_id
WHERE a.id = ?;
