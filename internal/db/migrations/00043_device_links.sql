-- +goose Up
-- Pairing the mobile app by QR code (#128): short-lived single-use codes
-- are account tokens with the purpose device_link. session_id is the session
-- that created the code: ending it ends the code, and the paired session
-- inherits its sign-in method. Other purposes leave it NULL.

-- SQLite can't change a CHECK constraint: rebuild account_tokens with the new
-- purpose. Nothing references the table.
CREATE TABLE account_tokens_new (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose    TEXT    NOT NULL CHECK (purpose IN ('password_reset', 'email_confirm', 'invitation', 'device_link')),
    token_hash BLOB    NOT NULL UNIQUE,
    address    TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    expires_at TEXT    NOT NULL,
    session_id INTEGER REFERENCES sessions (id) ON DELETE CASCADE
);

INSERT INTO account_tokens_new (id, user_id, purpose, token_hash, address, created_at, expires_at)
SELECT id, user_id, purpose, token_hash, address, created_at, expires_at FROM account_tokens;
DROP TABLE account_tokens;
ALTER TABLE account_tokens_new RENAME TO account_tokens;

CREATE INDEX account_tokens_user ON account_tokens (user_id, purpose);
