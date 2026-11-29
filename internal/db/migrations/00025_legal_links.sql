-- +goose Up
-- Legal notice and privacy policy links shown on every page (#59). Off by
-- default; turning them off keeps the addresses. The extra links are a JSON
-- array of at most five {label, url} objects, checked in Go.
ALTER TABLE instance_settings ADD COLUMN legal_enabled INTEGER NOT NULL DEFAULT 0 CHECK (legal_enabled IN (0, 1));
ALTER TABLE instance_settings ADD COLUMN legal_notice_url TEXT NOT NULL DEFAULT '' CHECK (length(legal_notice_url) <= 500);
ALTER TABLE instance_settings ADD COLUMN privacy_policy_url TEXT NOT NULL DEFAULT '' CHECK (length(privacy_policy_url) <= 500);
ALTER TABLE instance_settings ADD COLUMN legal_extra_links TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(legal_extra_links));
