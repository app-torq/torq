package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// Purposes of account tokens: links sent by mail (#60, #61) and codes that
// pair the mobile app (#128).
const (
	PurposePasswordReset = "password_reset"
	PurposeEmailConfirm  = "email_confirm"
	PurposeInvitation    = "invitation"
	PurposeDeviceLink    = "device_link"
)

// Lifetimes of the links.
const (
	ResetTTL   = 30 * time.Minute
	ConfirmTTL = 24 * time.Hour
	InviteTTL  = 7 * 24 * time.Hour
	// DeviceLinkTTL is short: the code is shown as a QR code on screen.
	DeviceLinkTTL = 2 * time.Minute
)

// ErrLinkInvalid is returned for a link that is unknown, expired, used,
// replaced, or no longer matches the account.
var ErrLinkInvalid = &apperr.Error{Status: http.StatusBadRequest, Code: "auth.link_invalid"}

// AccountTokens issues the single-use tokens of reset and confirmation links.
// Like session tokens, only their SHA-256 digests are stored.
type AccountTokens struct {
	DB    *db.DB
	Clock clock.Clock
}

func ttlOf(purpose string) time.Duration {
	switch purpose {
	case PurposeEmailConfirm:
		return ConfirmTTL
	case PurposeInvitation:
		return InviteTTL
	case PurposeDeviceLink:
		return DeviceLinkTTL
	}
	return ResetTTL
}

// Issue creates a token for userID sent to address and returns the raw token
// and its expiry. Older tokens of the user with the same purpose stop working.
func (t *AccountTokens) Issue(ctx context.Context, q *store.Queries, userID int64, purpose, address string) (string, time.Time, error) {
	return t.issue(ctx, q, userID, purpose, address, 0)
}

// IssueDeviceLink creates a code that pairs the mobile app, tied to the
// session sessionID that asked for it (0 for none): ending that session ends
// the code, and the paired session signs in the same way (#128).
func (t *AccountTokens) IssueDeviceLink(ctx context.Context, q *store.Queries, userID, sessionID int64) (string, time.Time, error) {
	return t.issue(ctx, q, userID, PurposeDeviceLink, "", sessionID)
}

func (t *AccountTokens) issue(ctx context.Context, q *store.Queries, userID int64, purpose, address string, sessionID int64) (string, time.Time, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	raw := base64.RawURLEncoding.EncodeToString(b)
	now := t.Clock.Now()
	expires := now.Add(ttlOf(purpose))
	if err := q.DeleteUserAccountTokens(ctx, store.DeleteUserAccountTokensParams{UserID: userID, Purpose: purpose}); err != nil {
		return "", time.Time{}, err
	}
	err := q.InsertAccountToken(ctx, store.InsertAccountTokenParams{
		UserID: userID, Purpose: purpose, TokenHash: hashToken(raw), Address: address,
		CreatedAt: clock.Timestamp(now), ExpiresAt: clock.Timestamp(expires),
		SessionID: sql.NullInt64{Int64: sessionID, Valid: sessionID != 0},
	})
	return raw, expires, err
}

// TakeDeviceLink uses up a pairing code and returns its user and the
// provider identity of the session that created it (0 for a local sign-in).
// A code whose session has expired is invalid.
func (t *AccountTokens) TakeDeviceLink(ctx context.Context, q *store.Queries, raw string) (userID, identityID int64, err error) {
	tok, err := t.Take(ctx, q, PurposeDeviceLink, raw)
	if err != nil {
		return 0, 0, err
	}
	if tok.SessionID.Valid {
		sess, err := q.GetLiveSession(ctx, store.GetLiveSessionParams{ID: tok.SessionID.Int64, ExpiresAt: clock.Timestamp(t.Clock.Now())})
		if errors.Is(err, sql.ErrNoRows) || (err == nil && sess.UserID != tok.UserID) {
			return 0, 0, ErrLinkInvalid
		}
		if err != nil {
			return 0, 0, err
		}
		identityID = sess.IdentityID.Int64
	}
	return tok.UserID, identityID, nil
}

// Take looks up a valid token and deletes it, so it can be used once. The
// caller runs it inside the transaction that acts on the token.
func (t *AccountTokens) Take(ctx context.Context, q *store.Queries, purpose, raw string) (store.AccountToken, error) {
	tok, err := t.Peek(ctx, q, purpose, raw)
	if err != nil {
		return store.AccountToken{}, err
	}
	return tok, q.DeleteAccountToken(ctx, tok.ID)
}

// Peek looks up a valid token without using it up, so opening a link's page
// (or a mail client previewing it) doesn't spend it.
func (t *AccountTokens) Peek(ctx context.Context, q *store.Queries, purpose, raw string) (store.AccountToken, error) {
	if raw == "" || len(raw) > 128 {
		return store.AccountToken{}, ErrLinkInvalid
	}
	tok, err := q.GetAccountToken(ctx, store.GetAccountTokenParams{
		Purpose: purpose, TokenHash: hashToken(raw), ExpiresAt: clock.Timestamp(t.Clock.Now()),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.AccountToken{}, ErrLinkInvalid
	}
	return tok, err
}

// PruneExpired removes expired tokens.
func (t *AccountTokens) PruneExpired(ctx context.Context) (int64, error) {
	return store.New(t.DB.Writer).DeleteExpiredAccountTokens(ctx, clock.Timestamp(t.Clock.Now()))
}
