-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: CreateUser :one
INSERT INTO users (username, display_name, role, role_id, locale, date_format, number_format, time_format, currency_code,
                   power_unit, distance_unit, volume_unit, torque_unit, pressure_unit, displacement_unit, length_unit,
                   fuel_economy_unit, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserByUsername :one
SELECT * FROM users WHERE username = ?;

-- name: ListUsers :many
SELECT * FROM users ORDER BY username COLLATE NOCASE;

-- name: UpdateUserProfile :one
UPDATE users SET username = ?, display_name = ?, updated_at = ? WHERE id = ? RETURNING *;

-- name: UpdateUserPreferences :one
UPDATE users
SET display_name = ?, locale = ?, date_format = ?, number_format = ?, time_format = ?,
    currency_code = ?, currency_symbol = ?, power_unit = ?, distance_unit = ?, volume_unit = ?,
    torque_unit = ?, pressure_unit = ?, displacement_unit = ?, length_unit = ?, fuel_economy_unit = ?, priority_display = ?,
    card_tag_limit = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: SetUserRole :one
UPDATE users SET role = ?, role_id = ?, updated_at = ? WHERE id = ? RETURNING *;

-- name: SetUserDisabled :one
UPDATE users SET disabled_at = ?, updated_at = ? WHERE id = ? RETURNING *;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = ?;

-- name: CountEnabledAdmins :one
SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL AND invited_at IS NULL;

-- name: CreateLocalIdentity :exec
INSERT INTO user_identities (user_id, provider, subject, password_hash, created_at)
VALUES (?, 'local', ?, ?, ?);

-- name: GetLocalIdentityByUsername :one
SELECT i.id AS identity_id, i.password_hash, u.id AS user_id
FROM user_identities i
JOIN users u ON u.id = i.user_id
WHERE i.provider = 'local' AND i.subject = ? AND u.disabled_at IS NULL;

-- name: GetLocalIdentityByUser :one
SELECT * FROM user_identities WHERE user_id = ? AND provider = 'local';

-- name: UpdatePasswordHash :exec
UPDATE user_identities SET password_hash = ? WHERE user_id = ? AND provider = 'local';

-- name: UpdateLocalSubject :exec
UPDATE user_identities SET subject = ? WHERE user_id = ? AND provider = 'local';

-- name: TouchLastLogin :exec
UPDATE user_identities SET last_login_at = ? WHERE id = ?;

-- name: CreatePendingUser :one
-- An invited user (#61): no identity until the invitation is accepted.
INSERT INTO users (username, display_name, role, role_id, locale, date_format, number_format, time_format, currency_code,
                   power_unit, distance_unit, volume_unit, torque_unit, pressure_unit, displacement_unit, length_unit,
                   fuel_economy_unit, email, email_confirmed_at, mfa_required, invited_at, invited_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: SetUserInvited :one
UPDATE users SET invited_at = ?, invited_by = ?, updated_at = ? WHERE id = ? AND invited_at IS NOT NULL RETURNING *;

-- name: AcceptPendingUser :one
UPDATE users SET username = ?, display_name = ?, email_confirmed_at = ?, invited_at = NULL, updated_at = ?
WHERE id = ? AND invited_at IS NOT NULL
RETURNING *;

-- name: GetOIDCIdentity :one
-- A provider identity and its user (#46).
SELECT sqlc.embed(user_identities), sqlc.embed(users)
FROM user_identities
JOIN users ON users.id = user_identities.user_id
WHERE user_identities.provider = 'oidc' AND user_identities.issuer = ? AND user_identities.subject = ?;

-- name: GetUserOIDCIdentity :one
SELECT * FROM user_identities WHERE user_id = ? AND provider = 'oidc';

-- name: ListOIDCIdentities :many
SELECT * FROM user_identities WHERE provider = 'oidc';

-- name: CreateOIDCIdentity :one
INSERT INTO user_identities (user_id, provider, subject, issuer, label, created_at, last_login_at)
VALUES (?, 'oidc', ?, ?, ?, ?, ?)
RETURNING id;

-- name: TouchOIDCIdentity :exec
UPDATE user_identities SET label = ?, last_login_at = ? WHERE id = ?;

-- name: DeleteUserOIDCIdentity :execrows
DELETE FROM user_identities WHERE user_id = ? AND provider = 'oidc';

-- name: CountLocalIdentities :one
SELECT COUNT(*) FROM user_identities WHERE user_id = ? AND provider = 'local';

-- name: ListLocalIdentityUsers :many
SELECT user_id FROM user_identities WHERE provider = 'local';
