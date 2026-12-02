-- +goose Up
-- Corrected and deleted readings (#80). Odometer and hour meter readings
-- without an owning service entry or project can be corrected or deleted.
-- The first original value and date are kept, and deletes are soft, so an
-- administrator can show the trail (mark_reading_corrections).
ALTER TABLE odometer_readings ADD COLUMN original_odometer_km INTEGER CHECK (original_odometer_km >= 0);
ALTER TABLE odometer_readings ADD COLUMN original_reading_date TEXT;
ALTER TABLE odometer_readings ADD COLUMN corrected_at TEXT;
ALTER TABLE odometer_readings ADD COLUMN deleted_at TEXT;

ALTER TABLE hour_meter_readings ADD COLUMN original_hours_tenths INTEGER CHECK (original_hours_tenths BETWEEN 0 AND 9999999);
ALTER TABLE hour_meter_readings ADD COLUMN original_reading_date TEXT;
ALTER TABLE hour_meter_readings ADD COLUMN corrected_at TEXT;
ALTER TABLE hour_meter_readings ADD COLUMN deleted_at TEXT;

ALTER TABLE instance_settings ADD COLUMN mark_reading_corrections INTEGER NOT NULL DEFAULT 0 CHECK (mark_reading_corrections IN (0, 1));
