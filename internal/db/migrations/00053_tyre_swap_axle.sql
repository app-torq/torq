-- +goose Up
-- A swap mounts or unmounts a set on one axle or on both (#214), so mixed
-- setups with different tyres front and rear can be tracked. Existing swaps
-- covered the whole vehicle.
ALTER TABLE tyre_swaps ADD COLUMN axle TEXT NOT NULL DEFAULT 'all' CHECK (axle IN ('all', 'front', 'rear'));
