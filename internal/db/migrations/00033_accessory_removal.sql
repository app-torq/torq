-- +goose Up
-- Accessories in the history (#79): what was received back when an
-- accessory was removed (sold, returned), and the readings at removal.
ALTER TABLE accessories ADD COLUMN refund_cents INTEGER CHECK (refund_cents >= 0);
ALTER TABLE accessories ADD COLUMN removed_odometer_km INTEGER CHECK (removed_odometer_km >= 0);
ALTER TABLE accessories ADD COLUMN removed_hour_meter_id INTEGER REFERENCES hour_meters (id) ON DELETE SET NULL;
ALTER TABLE accessories ADD COLUMN removed_hours_tenths INTEGER CHECK (removed_hours_tenths BETWEEN 0 AND 9999999);
