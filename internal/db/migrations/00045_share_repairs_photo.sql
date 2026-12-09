-- +goose Up
-- Public links show completed repair projects (#152), their symptom and root
-- cause, and the vehicle photo (#153) only when the owner turns these on.
ALTER TABLE vehicle_shares ADD COLUMN include_repairs INTEGER NOT NULL DEFAULT 0 CHECK (include_repairs IN (0, 1));
ALTER TABLE vehicle_shares ADD COLUMN include_repair_diagnosis INTEGER NOT NULL DEFAULT 0 CHECK (include_repair_diagnosis IN (0, 1));
ALTER TABLE vehicle_shares ADD COLUMN include_photo INTEGER NOT NULL DEFAULT 0 CHECK (include_photo IN (0, 1));
