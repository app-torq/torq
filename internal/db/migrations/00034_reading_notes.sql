-- +goose Up
-- A note on an odometer or hour meter reading (#80), e.g. "Replaced the
-- instrument cluster" when a reading is lower than the one before.
ALTER TABLE odometer_readings ADD COLUMN note TEXT NOT NULL DEFAULT '';
ALTER TABLE hour_meter_readings ADD COLUMN note TEXT NOT NULL DEFAULT '';

