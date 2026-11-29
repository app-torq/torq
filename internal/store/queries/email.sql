-- name: UpdateEmailSettings :one
UPDATE instance_settings
SET email_enabled      = ?,
    smtp_host          = ?,
    smtp_port          = ?,
    smtp_security      = ?,
    smtp_username      = ?,
    smtp_password      = ?,
    email_from_address = ?,
    email_from_name    = ?
WHERE id = 1
RETURNING *;

-- name: SetEmailEnabled :one
UPDATE instance_settings SET email_enabled = ? WHERE id = 1 RETURNING *;

-- name: SetEmailSuccess :exec
UPDATE instance_settings SET email_last_success_at = ? WHERE id = 1;

-- name: SetEmailError :exec
UPDATE instance_settings SET email_last_error = ?, email_last_error_at = ? WHERE id = 1;

-- name: InsertEmailDelivery :one
INSERT INTO email_deliveries (user_id, address, kind, reminder_id, subject, text_body, html_body, status,
                              attempt_count, next_attempt_at, last_error, last_detail, created_at, completed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: ClaimDueEmailDeliveries :many
SELECT * FROM email_deliveries
WHERE status = 'pending' AND next_attempt_at <= ?
ORDER BY next_attempt_at, id
LIMIT 20;

-- name: RecordEmailAttempt :exec
UPDATE email_deliveries
SET status = ?, attempt_count = ?, next_attempt_at = ?, last_error = ?, last_detail = ?, completed_at = ?
WHERE id = ?;

-- name: ListEmailDeliveries :many
SELECT id, user_id, address, kind, reminder_id, status, attempt_count, next_attempt_at, last_error, last_detail,
       created_at, completed_at
FROM email_deliveries ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?;

-- name: CountEmailDeliveries :one
SELECT COUNT(*) FROM email_deliveries;

-- name: PruneEmailDeliveries :execrows
DELETE FROM email_deliveries
WHERE status <> 'pending'
  AND id NOT IN (SELECT d.id FROM email_deliveries d WHERE d.status <> 'pending'
                 ORDER BY d.created_at DESC, d.id DESC LIMIT 500);

-- name: ListEmailRecipients :many
-- Enabled, accepted users with an address; callers filter by preference and access.
SELECT * FROM users WHERE email <> '' AND disabled_at IS NULL AND invited_at IS NULL ORDER BY id;

-- name: UpdateUserEmail :one
UPDATE users
SET email = ?, email_confirmed_at = ?, email_due_soon = ?, email_overdue = ?, email_weekly = ?, email_monthly = ?,
    email_weekly_sent_on = ?, email_monthly_sent_on = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: SetUserEmailAddress :one
UPDATE users SET email = ?, email_confirmed_at = ?, updated_at = ? WHERE id = ? RETURNING *;

-- name: SetUserEmailWeeklySent :exec
UPDATE users SET email_weekly_sent_on = ? WHERE id = ?;

-- name: SetUserEmailMonthlySent :exec
UPDATE users SET email_monthly_sent_on = ? WHERE id = ?;

-- name: EmailInUse :one
SELECT COUNT(*) FROM users WHERE email <> '' AND lower(email) = lower(CAST(sqlc.arg(email) AS TEXT)) AND id <> sqlc.arg(id);

-- name: SetUserEmailConfirmed :exec
UPDATE users SET email_confirmed_at = ? WHERE id = ?;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email <> '' AND lower(email) = lower(CAST(sqlc.arg(email) AS TEXT));

-- name: SetPasswordResetEnabled :exec
UPDATE instance_settings SET password_reset_enabled = ? WHERE id = 1;
