-- Handover package (#188): the files of a vehicle's records with the entry
-- each belongs to. The vehicle photo, condition report and damage mark photos
-- have none of these owners and are left out.

-- name: ListHandoverAttachments :many
-- entry_date and entry_title are '' where the owner has none; service
-- entries get their title from their items (ListHandoverServiceItems).
SELECT a.id, a.original_name, a.mime_type, a.size_bytes, a.created_at,
       a.service_log_id, a.repair_log_id, a.inspection_id, a.spec_entry_id, a.accessory_id, a.tyre_set_id,
       CAST(COALESCE(sl.service_date, rl.completed_on, rl.started_on, ins.inspection_date, ac.installed_on,
                     ts.purchase_date, '') AS TEXT) AS entry_date,
       CAST(COALESCE(rl.title, it.name, se.label, ac.name, ts.name, '') AS TEXT) AS entry_title
FROM attachments a
LEFT JOIN service_logs sl ON sl.id = a.service_log_id
LEFT JOIN repair_logs rl ON rl.id = a.repair_log_id
LEFT JOIN inspections ins ON ins.id = a.inspection_id
LEFT JOIN inspection_types it ON it.id = ins.inspection_type_id
LEFT JOIN vehicle_spec_entries se ON se.id = a.spec_entry_id
LEFT JOIN accessories ac ON ac.id = a.accessory_id
LEFT JOIN tyre_sets ts ON ts.id = a.tyre_set_id
WHERE COALESCE(sl.vehicle_id, rl.vehicle_id, ins.vehicle_id, se.vehicle_id, ac.vehicle_id, ts.vehicle_id) = sqlc.arg(vehicle_id)
ORDER BY a.id;

-- name: ListHandoverServiceItems :many
-- The items of a vehicle's service entries, which name the entries.
SELECT i.service_log_id, i.name, c.builtin_key, c.custom_name
FROM service_log_items i
JOIN service_logs l ON l.id = i.service_log_id
JOIN service_categories c ON c.id = i.category_id
WHERE l.vehicle_id = ?
ORDER BY i.service_log_id, i.sort_order, i.id;

-- name: ListHandoverLibraryDocuments :many
-- The vehicle's reference library documents; general ones are not included.
SELECT * FROM library_documents WHERE vehicle_id = ? ORDER BY title, id;
