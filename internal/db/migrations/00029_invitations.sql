-- +goose Up
-- Invitations by email (#61). An invitation creates the user at once,
-- pending until the invited person sets a username and password; invited_at
-- is set while pending and cleared on acceptance.
ALTER TABLE users ADD COLUMN invited_at TEXT;
ALTER TABLE users ADD COLUMN invited_by INTEGER REFERENCES users (id) ON DELETE SET NULL;

-- SQLite can't change a CHECK constraint: rebuild account_tokens and
-- email_deliveries with the invitation purpose and kind. Nothing references
-- either table.
CREATE TABLE account_tokens_new (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose    TEXT    NOT NULL CHECK (purpose IN ('password_reset', 'email_confirm', 'invitation')),
    token_hash BLOB    NOT NULL UNIQUE,
    address    TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    expires_at TEXT    NOT NULL
);

INSERT INTO account_tokens_new SELECT id, user_id, purpose, token_hash, address, created_at, expires_at FROM account_tokens;
DROP TABLE account_tokens;
ALTER TABLE account_tokens_new RENAME TO account_tokens;

CREATE INDEX account_tokens_user ON account_tokens (user_id, purpose);

CREATE TABLE email_deliveries_new (
    id              INTEGER PRIMARY KEY,
    user_id         INTEGER REFERENCES users (id) ON DELETE SET NULL,
    address         TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('reminder_due_soon', 'reminder_overdue', 'digest_weekly', 'digest_monthly', 'test',
                                                     'password_reset', 'email_confirm', 'password_changed', 'email_changed',
                                                     'invitation')),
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
