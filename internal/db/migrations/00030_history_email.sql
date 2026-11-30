-- +goose Up
-- History PDFs by email (#62): a new kind of email. SQLite can't change a
-- CHECK constraint, so email_deliveries is rebuilt as in 00029. Nothing
-- references it.
CREATE TABLE email_deliveries_new (
    id              INTEGER PRIMARY KEY,
    user_id         INTEGER REFERENCES users (id) ON DELETE SET NULL,
    address         TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('reminder_due_soon', 'reminder_overdue', 'digest_weekly', 'digest_monthly', 'test',
                                                     'password_reset', 'email_confirm', 'password_changed', 'email_changed',
                                                     'invitation', 'history')),
    reminder_id     INTEGER REFERENCES reminders (id) ON DELETE SET NULL,
    subject         TEXT    NOT NULL,
    text_body       TEXT    NOT NULL,
    html_body       TEXT    NOT NULL,
    status          TEXT    NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed')),
    attempt_count   INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count <= 4),
    next_attempt_at TEXT,
    last_error      TEXT    NOT NULL DEFAULT '',
    last_detail     TEXT    NOT NULL DEFAULT '',
    created_at      TEXT    NOT NULL,
    completed_at    TEXT
);

INSERT INTO email_deliveries_new SELECT id, user_id, address, kind, reminder_id, subject, text_body, html_body, status,
    attempt_count, next_attempt_at, last_error, last_detail, created_at, completed_at FROM email_deliveries;
DROP TABLE email_deliveries;
ALTER TABLE email_deliveries_new RENAME TO email_deliveries;

CREATE INDEX email_deliveries_due ON email_deliveries (status, next_attempt_at);
CREATE INDEX email_deliveries_log ON email_deliveries (created_at DESC);
