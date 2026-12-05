-- +goose Up
-- Work log entries for repair projects (#100): dated progress notes with
-- optional duration, plus optional attachment linkage to an entry.
CREATE TABLE repair_work_log (
    id               INTEGER PRIMARY KEY,
    repair_log_id    INTEGER NOT NULL REFERENCES repair_logs (id) ON DELETE CASCADE,
    logged_on        TEXT    NOT NULL,
    note             TEXT    NOT NULL CHECK (length(trim(note)) >= 1 AND length(note) <= 10000),
    duration_minutes INTEGER CHECK (duration_minutes IS NULL OR (duration_minutes >= 1 AND duration_minutes <= 1440)),
    created_by       INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL
);
CREATE INDEX idx_repair_work_log_repair ON repair_work_log (repair_log_id, logged_on, id);

-- Existing attachments keep NULL; deleting a work log entry clears the link
-- rather than deleting the photo from the repair project.
ALTER TABLE attachments ADD COLUMN work_log_entry_id INTEGER REFERENCES repair_work_log (id) ON DELETE SET NULL;
CREATE INDEX idx_attachments_work_log_entry ON attachments (work_log_entry_id) WHERE work_log_entry_id IS NOT NULL;
