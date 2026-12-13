-- Tool inventory (#185): storage locations, units, compartments, tools and
-- the tools a repair project needs.

-- name: CreateToolLocation :one
INSERT INTO tool_locations (name, notes, position, created_at, updated_at)
VALUES (?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM tool_locations), ?, ?)
RETURNING *;

-- name: GetToolLocation :one
SELECT * FROM tool_locations WHERE id = ?;

-- name: ListToolLocations :many
SELECT * FROM tool_locations ORDER BY position, id;

-- name: UpdateToolLocation :one
UPDATE tool_locations SET name = ?, notes = ?, updated_at = ? WHERE id = ?
RETURNING *;

-- name: SetToolLocationPosition :exec
UPDATE tool_locations SET position = ? WHERE id = ?;

-- name: DeleteToolLocation :exec
DELETE FROM tool_locations WHERE id = ?;

-- name: CreateToolUnit :one
INSERT INTO tool_units (location_id, kind, name, notes, columns, rows, position, created_at, updated_at)
VALUES (sqlc.arg(location_id), sqlc.arg(kind), sqlc.arg(name), sqlc.arg(notes), sqlc.arg(columns), sqlc.arg(rows),
        (SELECT COALESCE(MAX(u.position), 0) + 1 FROM tool_units u WHERE u.location_id = sqlc.arg(location_id)),
        sqlc.arg(created_at), sqlc.arg(updated_at))
RETURNING *;

-- name: GetToolUnit :one
SELECT * FROM tool_units WHERE id = ?;

-- name: ListToolUnits :many
SELECT * FROM tool_units ORDER BY location_id, position, id;

-- name: ListToolUnitsInLocation :many
SELECT * FROM tool_units WHERE location_id = ? ORDER BY position, id;

-- name: NextToolUnitPosition :one
SELECT CAST(COALESCE(MAX(position), 0) + 1 AS INTEGER) FROM tool_units WHERE location_id = ?;

-- name: UpdateToolUnit :one
UPDATE tool_units
SET location_id = ?, kind = ?, name = ?, notes = ?, columns = ?, rows = ?, position = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: SetToolUnitPosition :exec
UPDATE tool_units SET position = ? WHERE id = ? AND location_id = ?;

-- name: DeleteToolUnit :exec
DELETE FROM tool_units WHERE id = ?;

-- name: CreateToolCompartment :one
INSERT INTO tool_compartments (unit_id, kind, name, notes, col, row, col_span, row_span, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetToolCompartment :one
SELECT * FROM tool_compartments WHERE id = ?;

-- name: ListToolCompartments :many
SELECT * FROM tool_compartments ORDER BY unit_id, row, col, id;

-- name: ListToolCompartmentsInUnit :many
SELECT * FROM tool_compartments WHERE unit_id = ? ORDER BY row, col, id;

-- name: UpdateToolCompartment :one
UPDATE tool_compartments
SET unit_id = ?, kind = ?, name = ?, notes = ?, col = ?, row = ?, col_span = ?, row_span = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteToolCompartment :exec
DELETE FROM tool_compartments WHERE id = ?;

-- name: CountStoredTools :many
-- Stored tools per unit and compartment (compartment_id NULL: directly on
-- the unit); tools in a compartment count for its unit.
SELECT u.location_id, u.id AS unit_id, t.compartment_id, COUNT(*) AS tool_count
FROM tools t
LEFT JOIN tool_compartments c ON c.id = t.compartment_id
JOIN tool_units u ON u.id = COALESCE(c.unit_id, t.unit_id)
GROUP BY u.location_id, u.id, t.compartment_id;

-- name: CountUnstoredTools :one
SELECT COUNT(*) FROM tools WHERE unit_id IS NULL AND compartment_id IS NULL;

-- name: CreateTool :one
INSERT INTO tools (name, category, power_source, size_mm, standard, brand, model_number, material, voltage_v, notes,
                   unit_id, compartment_id, status, status_person, status_date, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateTool :exec
UPDATE tools
SET name = ?, category = ?, power_source = ?, size_mm = ?, standard = ?, brand = ?, model_number = ?, material = ?,
    voltage_v = ?, notes = ?, unit_id = ?, compartment_id = ?, status = ?, status_person = ?, status_date = ?,
    updated_at = ?
WHERE id = ?;

-- name: DeleteTool :exec
DELETE FROM tools WHERE id = ?;

-- name: ToolExists :one
SELECT EXISTS (SELECT 1 FROM tools WHERE id = ?);

-- name: GetToolWithPlace :one
-- A tool with its place: the compartment, unit and location it sits in.
SELECT t.*,
       c.name AS place_compartment_name, c.kind AS place_compartment_kind,
       u.id AS place_unit_id, u.name AS place_unit_name, u.kind AS place_unit_kind,
       l.id AS place_location_id, l.name AS place_location_name
FROM tools t
LEFT JOIN tool_compartments c ON c.id = t.compartment_id
LEFT JOIN tool_units u ON u.id = COALESCE(c.unit_id, t.unit_id)
LEFT JOIN tool_locations l ON l.id = u.location_id
WHERE t.id = ?;

-- name: ListToolsWithPlace :many
-- q matches text fields case-insensitively, or the size within 0.05 mm when
-- size_mm is given; status '' means any; unstored_only 1 lists tools without
-- a place; unit_id/compartment_id 0 mean any, otherwise tools directly there.
SELECT t.*,
       c.name AS place_compartment_name, c.kind AS place_compartment_kind,
       u.id AS place_unit_id, u.name AS place_unit_name, u.kind AS place_unit_kind,
       l.id AS place_location_id, l.name AS place_location_name
FROM tools t
LEFT JOIN tool_compartments c ON c.id = t.compartment_id
LEFT JOIN tool_units u ON u.id = COALESCE(c.unit_id, t.unit_id)
LEFT JOIN tool_locations l ON l.id = u.location_id
WHERE (CAST(sqlc.arg(q) AS TEXT) = ''
       OR t.name LIKE '%' || sqlc.arg(q) || '%'
       OR t.category LIKE '%' || sqlc.arg(q) || '%'
       OR t.brand LIKE '%' || sqlc.arg(q) || '%'
       OR t.model_number LIKE '%' || sqlc.arg(q) || '%'
       OR t.material LIKE '%' || sqlc.arg(q) || '%'
       OR t.notes LIKE '%' || sqlc.arg(q) || '%'
       OR (CAST(sqlc.narg(size_mm) AS REAL) IS NOT NULL AND abs(t.size_mm - CAST(sqlc.narg(size_mm) AS REAL)) < 0.05))
  AND (CAST(sqlc.arg(status) AS TEXT) = '' OR t.status = sqlc.arg(status))
  AND (CAST(sqlc.arg(unstored_only) AS INTEGER) = 0 OR (t.unit_id IS NULL AND t.compartment_id IS NULL))
  AND (CAST(sqlc.arg(unit_id) AS INTEGER) = 0 OR t.unit_id = sqlc.arg(unit_id))
  AND (CAST(sqlc.arg(compartment_id) AS INTEGER) = 0 OR t.compartment_id = sqlc.arg(compartment_id))
ORDER BY t.name COLLATE NOCASE, t.id
LIMIT sqlc.arg(lim);

-- name: ListToolCategories :many
SELECT DISTINCT category FROM tools WHERE category != '' ORDER BY category COLLATE NOCASE, category;

-- name: DeleteRepairLogTools :exec
DELETE FROM repair_log_tools WHERE repair_log_id = ?;

-- name: InsertRepairLogTool :exec
INSERT INTO repair_log_tools (repair_log_id, tool_id, position) VALUES (?, ?, ?);

-- name: ListRepairLogTools :many
-- The tools a repair project needs, in its order, with their places.
SELECT t.*,
       c.name AS place_compartment_name, c.kind AS place_compartment_kind,
       u.id AS place_unit_id, u.name AS place_unit_name, u.kind AS place_unit_kind,
       l.id AS place_location_id, l.name AS place_location_name
FROM repair_log_tools rt
JOIN tools t ON t.id = rt.tool_id
LEFT JOIN tool_compartments c ON c.id = t.compartment_id
LEFT JOIN tool_units u ON u.id = COALESCE(c.unit_id, t.unit_id)
LEFT JOIN tool_locations l ON l.id = u.location_id
WHERE rt.repair_log_id = ?
ORDER BY rt.position, t.id;

-- name: ListToolRepairs :many
-- The repair projects that need a tool, limited to the vehicles in scope
-- (NULL: all), newest first.
SELECT r.id, r.title, r.status, r.vehicle_id
FROM repair_log_tools rt
JOIN repair_logs r ON r.id = rt.repair_log_id
WHERE rt.tool_id = sqlc.arg(tool_id)
  AND (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR r.vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))
ORDER BY r.updated_at DESC, r.id DESC;
