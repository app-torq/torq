-- name: InsertAccountToken :exec
INSERT INTO account_tokens (user_id, purpose, token_hash, address, created_at, expires_at, session_id)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: DeleteUserAccountTokens :exec
DELETE FROM account_tokens WHERE user_id = ? AND purpose = ?;

-- name: DeleteAllUserAccountTokens :exec
DELETE FROM account_tokens WHERE user_id = ?;

-- name: GetAccountToken :one
SELECT * FROM account_tokens WHERE purpose = ? AND token_hash = ? AND expires_at > ?;

-- name: DeleteAccountToken :exec
DELETE FROM account_tokens WHERE id = ?;

-- name: DeleteExpiredAccountTokens :execrows
DELETE FROM account_tokens WHERE expires_at <= ?;
