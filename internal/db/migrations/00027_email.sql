-- +goose Up
-- Email through the operator's SMTP server (#55, Constitution 4.0.0). Off by
-- default: nothing is sent until an administrator configures a server and a
-- user opts in.
ALTER TABLE instance_settings ADD COLUMN email_enabled INTEGER NOT NULL DEFAULT 0 CHECK (email_enabled IN (0, 1));
ALTER TABLE instance_settings ADD COLUMN smtp_host TEXT NOT NULL DEFAULT '' CHECK (length(smtp_host) <= 253);
ALTER TABLE instance_settings ADD COLUMN smtp_port INTEGER NOT NULL DEFAULT 587 CHECK (smtp_port BETWEEN 1 AND 65535);
ALTER TABLE instance_settings ADD COLUMN smtp_security TEXT NOT NULL DEFAULT 'starttls' CHECK (smtp_security IN ('tls', 'starttls', 'none'));
ALTER TABLE instance_settings ADD COLUMN smtp_username TEXT NOT NULL DEFAULT '' CHECK (length(smtp_username) <= 255);
-- Sealed with the data directory's secret.key; never returned by the API.
ALTER TABLE instance_settings ADD COLUMN smtp_password BLOB;
ALTER TABLE instance_settings ADD COLUMN email_from_address TEXT NOT NULL DEFAULT '' CHECK (length(email_from_address) <= 254);
ALTER TABLE instance_settings ADD COLUMN email_from_name TEXT NOT NULL DEFAULT '' CHECK (length(email_from_name) <= 120);
ALTER TABLE instance_settings ADD COLUMN email_last_success_at TEXT;
ALTER TABLE instance_settings ADD COLUMN email_last_error TEXT NOT NULL DEFAULT '';
ALTER TABLE instance_settings ADD COLUMN email_last_error_at TEXT;

ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '' CHECK (length(email) <= 254);
ALTER TABLE users ADD COLUMN email_due_soon INTEGER NOT NULL DEFAULT 0 CHECK (email_due_soon IN (0, 1));
ALTER TABLE users ADD COLUMN email_overdue INTEGER NOT NULL DEFAULT 0 CHECK (email_overdue IN (0, 1));
ALTER TABLE users ADD COLUMN email_weekly INTEGER NOT NULL DEFAULT 0 CHECK (email_weekly IN (0, 1));
ALTER TABLE users ADD COLUMN email_monthly INTEGER NOT NULL DEFAULT 0 CHECK (email_monthly IN (0, 1));
ALTER TABLE users ADD COLUMN email_weekly_sent_on TEXT;
ALTER TABLE users ADD COLUMN email_monthly_sent_on TEXT;

CREATE UNIQUE INDEX users_email ON users (lower(email)) WHERE email <> '';

-- Outbox and delivery log, like webhook_deliveries. The message is rendered
-- when it is queued, so it describes the reminder as it was at the change.
CREATE TABLE email_deliveries (
    id              INTEGER PRIMARY KEY,
    user_id         INTEGER REFERENCES users (id) ON DELETE SET NULL,
    address         TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('reminder_due_soon', 'reminder_overdue', 'digest_weekly', 'digest_monthly', 'test')),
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

CREATE INDEX email_deliveries_due ON email_deliveries (status, next_attempt_at);
CREATE INDEX email_deliveries_log ON email_deliveries (created_at DESC);
