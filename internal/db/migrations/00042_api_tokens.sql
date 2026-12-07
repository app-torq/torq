-- +goose Up
-- Scoped API tokens for automations (#105).

CREATE TABLE api_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    token_prefix TEXT    NOT NULL,
    token_hash   BLOB    NOT NULL UNIQUE,
    scopes       TEXT    NOT NULL,
    all_vehicles INTEGER NOT NULL DEFAULT 1,
    expires_at   TEXT,
    created_at   TEXT    NOT NULL,
    last_used_at TEXT,
    last_used_ip TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX idx_api_tokens_user_id ON api_tokens(user_id);

CREATE TABLE api_token_vehicles (
    token_id   INTEGER NOT NULL REFERENCES api_tokens(id) ON DELETE CASCADE,
    vehicle_id INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    PRIMARY KEY (token_id, vehicle_id)
);
