-- +goose Up
-- Service item defaults (#102): the parts a service plan item uses, filled
-- into new service entry items. The quantity is stored in mL with the unit
-- it was entered in, like service_log_items. Lengths and the pairing of
-- amount and unit are checked in Go.
ALTER TABLE service_plan_items ADD COLUMN parts_brand TEXT NOT NULL DEFAULT '';
ALTER TABLE service_plan_items ADD COLUMN parts_specification TEXT NOT NULL DEFAULT '';
ALTER TABLE service_plan_items ADD COLUMN parts_quantity_ml INTEGER CHECK (parts_quantity_ml > 0);
ALTER TABLE service_plan_items ADD COLUMN parts_quantity_unit TEXT CHECK (parts_quantity_unit IN ('L', 'mL', 'qt', 'gal', 'fl_oz'));
ALTER TABLE service_plan_items ADD COLUMN parts_oem_part_number TEXT NOT NULL DEFAULT '';
ALTER TABLE service_plan_items ADD COLUMN parts_aftermarket_part_number TEXT NOT NULL DEFAULT '';
