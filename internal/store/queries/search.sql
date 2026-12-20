-- Read-only queries for whole-garage search (#101).
-- Cost columns are never selected so search results cannot leak financial data.

-- name: SearchVehicles :many
SELECT v.id, v.make, v.model, v.chassis_code, v.model_year, v.engine_code, v.vin, v.license_plate, v.updated_at
FROM vehicles v
WHERE (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR v.id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
  AND (
       (LOWER(v.make || ' ' || v.model || ' ' || v.chassis_code || ' ' || COALESCE(CAST(v.model_year AS TEXT), '')) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(v.engine_code) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (CAST(sqlc.arg(skip_vehicle_ids) AS INTEGER) = 0 AND (
          (LOWER(COALESCE(v.vin, '')) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
       OR (LOWER(COALESCE(v.license_plate, '')) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    ))
  )
ORDER BY v.updated_at DESC, v.id DESC;

-- name: SearchServiceLogs :many
SELECT sl.id, sl.vehicle_id, sl.service_date, sl.notes,
       v.make AS vehicle_make, v.model AS vehicle_model, v.chassis_code AS vehicle_chassis_code, v.model_year AS vehicle_model_year
FROM service_logs sl
JOIN vehicles v ON v.id = sl.vehicle_id
WHERE (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR sl.vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
  AND (
       (CAST(sqlc.arg(skip_notes) AS INTEGER) = 0 AND (LOWER(sl.notes) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\'))
    OR EXISTS (
         SELECT 1
         FROM service_log_items sli
         JOIN service_categories sc ON sc.id = sli.category_id
         WHERE sli.service_log_id = sl.id
           AND (
                (LOWER(COALESCE(sc.custom_name, '')) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(REPLACE(COALESCE(sc.builtin_key, ''), '_', ' ')) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(sli.name) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(sli.brand) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(sli.specification) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(sli.oem_part_number) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(sli.aftermarket_part_number) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (REPLACE(REPLACE(REPLACE(LOWER(sli.oem_part_number), ' ', ''), '-', ''), '.', '') LIKE CAST(sqlc.arg(norm_pattern) AS TEXT) ESCAPE '\')
             OR (REPLACE(REPLACE(REPLACE(LOWER(sli.aftermarket_part_number), ' ', ''), '-', ''), '.', '') LIKE CAST(sqlc.arg(norm_pattern) AS TEXT) ESCAPE '\')
           )
       )
  )
ORDER BY sl.service_date DESC, sl.id DESC;

-- name: ListServiceLogItemsByLogIDs :many
SELECT sli.id, sli.service_log_id, sli.category_id, sli.name, sli.brand, sli.specification,
       sli.oem_part_number, sli.aftermarket_part_number, sli.sort_order,
       sc.builtin_key AS category_builtin_key, sc.custom_name AS category_custom_name
FROM service_log_items sli
JOIN service_categories sc ON sc.id = sli.category_id
WHERE sli.service_log_id IN (SELECT value FROM json_each(CAST(sqlc.arg(log_ids) AS TEXT)))
ORDER BY sli.service_log_id, sli.sort_order, sli.id;

-- name: SearchRepairLogs :many
SELECT rl.id, rl.vehicle_id, rl.title, rl.status, rl.symptom, rl.root_cause, rl.procedure_notes, rl.special_tools,
       rl.started_on, rl.completed_on, rl.created_at, rl.updated_at,
       v.make AS vehicle_make, v.model AS vehicle_model, v.chassis_code AS vehicle_chassis_code, v.model_year AS vehicle_model_year
FROM repair_logs rl
JOIN vehicles v ON v.id = rl.vehicle_id
WHERE (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR rl.vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
  AND (
       (LOWER(rl.title) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(rl.symptom) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(rl.root_cause) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(rl.special_tools) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (CAST(sqlc.arg(skip_notes) AS INTEGER) = 0 AND (LOWER(rl.procedure_notes) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\'))
    OR EXISTS (
         SELECT 1 FROM repair_fault_codes rfc
         WHERE rfc.repair_log_id = rl.id
           AND (LOWER(rfc.code) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
       )
    OR EXISTS (
         SELECT 1 FROM repair_log_tags rlt
         JOIN repair_tags rt ON rt.id = rlt.tag_id
         WHERE rlt.repair_log_id = rl.id
           AND (LOWER(rt.name) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
       )
    OR EXISTS (
         SELECT 1 FROM repair_parts rp
         WHERE rp.repair_log_id = rl.id
           AND (
                (LOWER(rp.name) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(rp.aftermarket_brand) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(rp.oem_part_number) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(rp.aftermarket_part_number) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (REPLACE(REPLACE(REPLACE(LOWER(rp.oem_part_number), ' ', ''), '-', ''), '.', '') LIKE CAST(sqlc.arg(norm_pattern) AS TEXT) ESCAPE '\')
             OR (REPLACE(REPLACE(REPLACE(LOWER(rp.aftermarket_part_number), ' ', ''), '-', ''), '.', '') LIKE CAST(sqlc.arg(norm_pattern) AS TEXT) ESCAPE '\')
           )
       )
    OR (CAST(sqlc.arg(skip_notes) AS INTEGER) = 0 AND EXISTS (
         SELECT 1 FROM repair_work_log rwl
         WHERE rwl.repair_log_id = rl.id
           AND (LOWER(rwl.note) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
       ))
  )
ORDER BY COALESCE(rl.completed_on, rl.started_on, substr(rl.created_at, 1, 10)) DESC, rl.id DESC;

-- name: ListRepairFaultCodesByLogIDs :many
SELECT id, repair_log_id, code
FROM repair_fault_codes
WHERE repair_log_id IN (SELECT value FROM json_each(CAST(sqlc.arg(log_ids) AS TEXT)))
ORDER BY repair_log_id, id;

-- name: ListRepairTagsByLogIDs :many
SELECT rt.repair_log_id, t.name
FROM repair_log_tags rt
JOIN repair_tags t ON t.id = rt.tag_id
WHERE rt.repair_log_id IN (SELECT value FROM json_each(CAST(sqlc.arg(log_ids) AS TEXT)))
ORDER BY rt.repair_log_id, t.name COLLATE NOCASE, t.id;

-- name: ListRepairPartsForSearchByLogIDs :many
SELECT id, repair_log_id, name, oem_part_number, aftermarket_brand, aftermarket_part_number, sort_order
FROM repair_parts
WHERE repair_log_id IN (SELECT value FROM json_each(CAST(sqlc.arg(log_ids) AS TEXT)))
ORDER BY repair_log_id, sort_order, id;

-- name: ListRepairWorkLogNotesByLogIDs :many
SELECT id, repair_log_id, logged_on, note
FROM repair_work_log
WHERE repair_log_id IN (SELECT value FROM json_each(CAST(sqlc.arg(log_ids) AS TEXT)))
ORDER BY repair_log_id, logged_on ASC, id ASC;

-- name: SearchAccessories :many
SELECT a.id, a.vehicle_id, a.name, a.manufacturer, a.model, a.part_number, a.notes, a.installed_on, a.purchased_on, a.created_at,
       v.make AS vehicle_make, v.model AS vehicle_model, v.chassis_code AS vehicle_chassis_code, v.model_year AS vehicle_model_year
FROM accessories a
JOIN vehicles v ON v.id = a.vehicle_id
WHERE (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR a.vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
  AND (
       (LOWER(a.name) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(a.manufacturer) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(a.model) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(a.part_number) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (REPLACE(REPLACE(REPLACE(LOWER(a.part_number), ' ', ''), '-', ''), '.', '') LIKE CAST(sqlc.arg(norm_pattern) AS TEXT) ESCAPE '\')
    OR (CAST(sqlc.arg(skip_notes) AS INTEGER) = 0 AND (LOWER(a.notes) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\'))
  )
ORDER BY COALESCE(a.installed_on, a.purchased_on, substr(a.created_at, 1, 10)) DESC, a.id DESC;

-- name: SearchVehicleSpecs :many
SELECT vs.vehicle_id, vs.oil_filter_part_number, vs.engine_oil_viscosity, vs.engine_oil_spec,
       vs.transmission_fluid_spec, vs.differential_fluid_spec, vs.brake_fluid_spec, vs.coolant_spec,
       vs.fork_oil_spec, vs.spark_plug_type, vs.tire_size_front, vs.tire_size_rear, vs.chain_size,
       vs.final_drive, vs.updated_at,
       v.make AS vehicle_make, v.model AS vehicle_model, v.chassis_code AS vehicle_chassis_code, v.model_year AS vehicle_model_year
FROM vehicle_specs vs
JOIN vehicles v ON v.id = vs.vehicle_id
WHERE (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR vs.vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
  AND (
       (LOWER(vs.oil_filter_part_number) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (REPLACE(REPLACE(REPLACE(LOWER(vs.oil_filter_part_number), ' ', ''), '-', ''), '.', '') LIKE CAST(sqlc.arg(norm_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.engine_oil_viscosity) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.engine_oil_spec) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.transmission_fluid_spec) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.differential_fluid_spec) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.brake_fluid_spec) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.coolant_spec) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.fork_oil_spec) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.spark_plug_type) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.tire_size_front) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.tire_size_rear) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(vs.chain_size) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR (LOWER(COALESCE(vs.final_drive, '')) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
    OR EXISTS (
         SELECT 1 FROM vehicle_spec_entries vse
         WHERE vse.vehicle_id = vs.vehicle_id
           AND (
                (LOWER(vse.label) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
             OR (LOWER(vse.value) LIKE CAST(sqlc.arg(text_pattern) AS TEXT) ESCAPE '\')
           )
       )
  )
ORDER BY vs.updated_at DESC, vs.vehicle_id DESC;

-- name: ListVehicleSpecEntriesByVehicleIDs :many
SELECT id, vehicle_id, label, value, sort_order
FROM vehicle_spec_entries
WHERE vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.arg(vehicle_ids) AS TEXT)))
ORDER BY vehicle_id, sort_order, id;
