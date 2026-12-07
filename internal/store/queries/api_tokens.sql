-- name: CreateAPIToken :one
INSERT INTO api_tokens (user_id, name, token_prefix, token_hash, scopes, all_vehicles, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: AddAPITokenVehicle :exec
INSERT INTO api_token_vehicles (token_id, vehicle_id)
VALUES (?, ?);

-- name: ListAPITokensByUser :many
SELECT * FROM api_tokens
WHERE user_id = ?
ORDER BY created_at DESC, id DESC;

-- name: ListAPITokenVehiclesByUser :many
SELECT tv.token_id, tv.vehicle_id
FROM api_token_vehicles tv
JOIN api_tokens t ON t.id = tv.token_id
WHERE t.user_id = ?
ORDER BY tv.vehicle_id;

-- name: ListAPITokenVehicles :many
SELECT vehicle_id FROM api_token_vehicles
WHERE token_id = ?
ORDER BY vehicle_id;

-- name: GetAPITokenByHash :one
SELECT sqlc.embed(api_tokens), sqlc.embed(users)
FROM api_tokens
JOIN users ON users.id = api_tokens.user_id
WHERE api_tokens.token_hash = ? AND users.disabled_at IS NULL AND users.invited_at IS NULL;

-- name: TouchAPIToken :exec
UPDATE api_tokens SET last_used_at = ?, last_used_ip = ? WHERE id = ?;

-- name: DeleteOwnAPIToken :execrows
DELETE FROM api_tokens WHERE id = ? AND user_id = ?;
