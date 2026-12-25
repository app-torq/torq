-- name: CreateHourMeter :one
INSERT INTO hour_meters (vehicle_id, name, current_hours_tenths, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
RETURNING *;

-- name: GetHourMeter :one
SELECT * FROM hour_meters WHERE id = ?;

-- name: ListHourMetersForVehicles :many
SELECT * FROM hour_meters WHERE vehicle_id IN (sqlc.slice(ids)) ORDER BY vehicle_id, id;

-- name: ListAllHourMeters :many
SELECT * FROM hour_meters ORDER BY vehicle_id, id;

-- name: RenameHourMeter :one
UPDATE hour_meters SET name = ?, updated_at = ? WHERE id = ? RETURNING *;

-- name: SetHourMeterCurrent :exec
UPDATE hour_meters SET current_hours_tenths = ?, updated_at = ? WHERE id = ?;

-- name: DeleteHourMeter :exec
DELETE FROM hour_meters WHERE id = ?;

-- name: CountHourMeterEntryReadings :one
SELECT CAST(COUNT(service_log_id) AS INTEGER) AS service_logs, CAST(COUNT(repair_log_id) AS INTEGER) AS repairs
FROM hour_meter_readings WHERE hour_meter_id = ?;

-- name: InsertHourMeterReading :one
INSERT INTO hour_meter_readings (hour_meter_id, reading_date, hours_tenths, source, service_log_id, repair_log_id, created_at, note)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: ListHourMeterReadings :many
-- Deleted readings only with include_deleted (mark_reading_corrections, #80).
-- The previous value is the next older live reading's, whatever the filter and
-- page; deleted readings have none (#262).
SELECT r.id, r.hour_meter_id, r.reading_date, r.hours_tenths, r.source, r.created_at, r.service_log_id, r.repair_log_id,
       r.original_hours_tenths, r.original_reading_date, r.corrected_at, r.deleted_at, r.note,
       p.hours_tenths AS previous_hours_tenths
FROM hour_meter_readings r
LEFT JOIN hour_meter_readings p ON p.id = (
    SELECT o.id FROM hour_meter_readings o
    WHERE o.hour_meter_id = r.hour_meter_id AND o.deleted_at IS NULL AND r.deleted_at IS NULL
      AND (o.reading_date, o.hours_tenths, o.id) < (r.reading_date, r.hours_tenths, r.id)
    ORDER BY o.reading_date DESC, o.hours_tenths DESC, o.id DESC
    LIMIT 1
)
WHERE r.hour_meter_id = sqlc.arg(hour_meter_id)
  AND (r.deleted_at IS NULL OR CAST(sqlc.arg(include_deleted) AS INTEGER) = 1)
  AND (sqlc.narg(from_date) IS NULL OR r.reading_date >= sqlc.narg(from_date))
  AND (sqlc.narg(to_date) IS NULL OR r.reading_date <= sqlc.narg(to_date))
ORDER BY r.reading_date DESC, r.hours_tenths DESC, r.id DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountHourMeterReadings :one
SELECT COUNT(*) FROM hour_meter_readings
WHERE hour_meter_id = sqlc.arg(hour_meter_id)
  AND (deleted_at IS NULL OR CAST(sqlc.arg(include_deleted) AS INTEGER) = 1)
  AND (sqlc.narg(from_date) IS NULL OR reading_date >= sqlc.narg(from_date))
  AND (sqlc.narg(to_date) IS NULL OR reading_date <= sqlc.narg(to_date));

-- name: ListServiceLogMeterReadings :many
SELECT service_log_id, hour_meter_id, hours_tenths FROM hour_meter_readings
WHERE service_log_id IN (sqlc.slice(ids))
ORDER BY service_log_id, hour_meter_id;

-- name: ListRepairMeterReadings :many
SELECT repair_log_id, hour_meter_id, hours_tenths FROM hour_meter_readings
WHERE repair_log_id IN (sqlc.slice(ids))
ORDER BY repair_log_id, hour_meter_id;

-- name: DeleteServiceLogMeterReadings :exec
DELETE FROM hour_meter_readings WHERE service_log_id = ?;

-- name: DeleteRepairMeterReadings :exec
DELETE FROM hour_meter_readings WHERE repair_log_id = ?;

-- name: CountRemindersOnlyByHours :one
SELECT CAST(COUNT(*) AS INTEGER) FROM reminders
WHERE hour_meter_id = ? AND interval_km IS NULL AND interval_months IS NULL AND interval_days IS NULL;

-- name: ClearRemindersHourMeter :exec
-- Reminders that also have a distance or time interval drop their hours dimension.
UPDATE reminders SET hour_meter_id = NULL, interval_hours = NULL, lead_hours = NULL, start_hours_tenths = NULL,
    last_done_hours_tenths = NULL, next_due_hours_tenths = NULL, updated_at = ?
WHERE hour_meter_id = ?;

-- name: GetHourMeterReading :one
SELECT * FROM hour_meter_readings WHERE id = ? AND hour_meter_id = ? AND deleted_at IS NULL;

-- name: CorrectHourMeterReading :exec
-- The first correction keeps the original value and date (#80).
UPDATE hour_meter_readings
SET original_hours_tenths = COALESCE(original_hours_tenths, hours_tenths),
    original_reading_date = COALESCE(original_reading_date, reading_date),
    hours_tenths = sqlc.arg(hours_tenths), reading_date = sqlc.arg(reading_date), corrected_at = sqlc.arg(corrected_at),
    note = sqlc.arg(note)
WHERE id = sqlc.arg(id);

-- name: SoftDeleteHourMeterReading :exec
UPDATE hour_meter_readings SET deleted_at = ? WHERE id = ?;

-- name: ListLiveHourMeterReadings :many
-- A meter's readings that count, newest first (history order).
SELECT id, reading_date, hours_tenths, source FROM hour_meter_readings
WHERE hour_meter_id = ? AND deleted_at IS NULL
ORDER BY reading_date DESC, hours_tenths DESC, id DESC;

-- name: SetHourMeterReadingNote :exec
-- A note alone doesn't count as a correction (#80).
UPDATE hour_meter_readings SET note = ? WHERE id = ?;
