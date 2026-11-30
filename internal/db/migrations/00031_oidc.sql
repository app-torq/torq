-- +goose Up
-- Sign in with OpenID Connect (#46). Provider identities are 'oidc' rows in
-- user_identities, unique per issuer and subject. SQLite can't drop the
-- table-level UNIQUE (provider, subject), so the table is rebuilt with
-- partial indexes instead. Nothing references user_identities yet.
CREATE TABLE user_identities_new (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider      TEXT    NOT NULL CHECK (provider IN ('local', 'oidc')),
    subject       TEXT    NOT NULL CHECK (length(subject) <= 255),
    issuer        TEXT    ,
    password_hash TEXT    ,
    -- label is the provider's email or preferred_username at the last link
    -- or sign-in, shown to the user and administrators.
    label         TEXT    NOT NULL DEFAULT '' CHECK (length(label) <= 254),
    created_at    TEXT    NOT NULL,
    last_login_at TEXT    ,
    CHECK ((provider = 'local') = (password_hash IS NOT NULL)),
    CHECK ((provider = 'oidc') = (issuer IS NOT NULL))
);

INSERT INTO user_identities_new (id, user_id, provider, subject, issuer, password_hash, label, created_at, last_login_at)
SELECT id, user_id, provider, subject, NULL, password_hash, '', created_at, last_login_at FROM user_identities;
DROP TABLE user_identities;
ALTER TABLE user_identities_new RENAME TO user_identities;

CREATE INDEX user_identities_user ON user_identities (user_id);
CREATE UNIQUE INDEX user_identities_local_subject ON user_identities (subject) WHERE provider = 'local';
CREATE UNIQUE INDEX user_identities_oidc_subject ON user_identities (issuer, subject) WHERE provider = 'oidc';
CREATE UNIQUE INDEX user_identities_one_local ON user_identities (user_id) WHERE provider = 'local';
CREATE UNIQUE INDEX user_identities_one_oidc ON user_identities (user_id) WHERE provider = 'oidc';

-- Sessions started through the provider remember the identity, so removing
-- the link ends them. NULL for password, passkey and setup sign-ins.
ALTER TABLE sessions ADD COLUMN identity_id INTEGER REFERENCES user_identities (id) ON DELETE CASCADE;
CREATE INDEX sessions_identity ON sessions (identity_id);
