-- name: ListServicePlanItems :many
SELECT * FROM service_plan_items WHERE vehicle_id = ? ORDER BY sort_order, id;

-- name: ListServicePlanItemsForVehicles :many
SELECT * FROM service_plan_items WHERE vehicle_id IN (sqlc.slice(ids)) ORDER BY vehicle_id, sort_order, id;

-- name: DeleteServicePlanItems :exec
DELETE FROM service_plan_items WHERE vehicle_id = ?;

-- name: InsertServicePlanItem :one
INSERT INTO service_plan_items (vehicle_id, service_category_id, interval_km, interval_months, interval_hours,
                                note, sort_order, created_at, updated_at,
                                parts_brand, parts_specification, parts_quantity_ml, parts_quantity_unit,
                                parts_oem_part_number, parts_aftermarket_part_number)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;
