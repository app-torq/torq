-- +goose Up
-- Vehicle sale (#188): a sold vehicle is archived and keeps its sale date,
-- the odometer at handover and an optional price. NULL sold_on = not sold;
-- restoring the vehicle from the archive clears all three.
ALTER TABLE vehicles ADD COLUMN sold_on TEXT;
ALTER TABLE vehicles ADD COLUMN sold_odometer_km INTEGER CHECK (sold_odometer_km IS NULL OR sold_odometer_km >= 0);
ALTER TABLE vehicles ADD COLUMN sale_price_cents INTEGER CHECK (sale_price_cents IS NULL OR sale_price_cents >= 0);
