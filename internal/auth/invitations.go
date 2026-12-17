package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth/local"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/store"
)

// Invitations by email (#61): an invitation creates the user at once,
// pending until the invited person chooses a username and password.

// ErrInvitationPending refuses actions that need an accepted account.
func ErrInvitationPending() *apperr.Error { return apperr.Conflict("user.invitation_pending", nil) }

// ErrNotInvited refuses invitation actions on an accepted account.
func ErrNotInvited() *apperr.Error { return apperr.Conflict("user.not_invited", nil) }

// placeholderPrefix starts the stored username of a pending user. "~" is
// outside usernameRe, so no real username can collide with it.
const placeholderPrefix = "~inv-"

func placeholderUsername() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return placeholderPrefix + hex.EncodeToString(b), nil
}

// NewInvitation is what an administrator sets up front.
type NewInvitation struct {
	Email       string
	RoleID      int64
	Role        Role // legacy admin/member, as in NewUser
	MFARequired bool
	Locale      string
	InvitedBy   int64
}

// InvitationExpiry is when an invitation sent at invitedAt stops working.
func InvitationExpiry(invitedAt string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, invitedAt)
	return t.Add(InviteTTL), err
}

// Invite creates a pending user inside the caller's transaction. The address
// was validated by the caller and counts as confirmed, since an
// administrator entered it.
func (u *Users) Invite(ctx context.Context, q *store.Queries, in NewInvitation) (User, error) {
	var v apperr.Validation
	v.Check(!i18n.Supported(in.Locale), "locale", "validation.invalid_choice")
	v.Check(in.Role != "" && in.Role != RoleAdmin && in.Role != RoleMember, "role", "validation.invalid_choice")
	v.Check(strings.TrimSpace(in.Email) == "", "email", "validation.required")
	if err := v.Err(); err != nil {
		return User{}, err
	}
	role, err := resolveRole(ctx, q, in.RoleID, in.Role)
	if err != nil {
		return User{}, err
	}
	username, err := placeholderUsername()
	if err != nil {
		return User{}, err
	}
	settings, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return User{}, err
	}
	f := DefaultsFromStore(settings)
	now := clock.Timestamp(u.Clock.Now())
	row, err := q.CreatePendingUser(ctx, store.CreatePendingUserParams{
		Username: username, DisplayName: displayNameFrom(in.Email), Role: string(legacyRole(role)),
		RoleID: sql.NullInt64{Int64: role.ID, Valid: true}, Locale: in.Locale,
		DateFormat: f.DateFormat, NumberFormat: f.NumberFormat, TimeFormat: f.TimeFormat, CurrencyCode: f.CurrencyCode,
		PowerUnit: f.PowerUnit, DistanceUnit: f.DistanceUnit, VolumeUnit: f.VolumeUnit, TorqueUnit: f.TorqueUnit,
		PressureUnit: f.PressureUnit, DisplacementUnit: f.DisplacementUnit, LengthUnit: f.LengthUnit,
		FuelEconomyUnit: f.FuelEconomyUnit, Email: strings.TrimSpace(in.Email), EmailConfirmedAt: sql.NullString{String: now, Valid: true},
		MfaRequired: boolInt(in.MFARequired), InvitedAt: sql.NullString{String: now, Valid: true},
		InvitedBy: sql.NullInt64{Int64: in.InvitedBy, Valid: in.InvitedBy != 0}, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return User{}, err
	}
	return FromStore(row), nil
}

// displayNameFrom suggests a display name from an address's local part; the
// invited person can change it on the accept page.
func displayNameFrom(email string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(email), "@")
	if name == "" {
		name = email
	}
	if utf8.RuneCountInString(name) > 64 {
		name = string([]rune(name)[:64])
	}
	return name
}

// MarkInvited records a resent invitation inside the caller's transaction.
func (u *Users) MarkInvited(ctx context.Context, q *store.Queries, id, by int64) (User, error) {
	now := clock.Timestamp(u.Clock.Now())
	row, err := q.SetUserInvited(ctx, store.SetUserInvitedParams{
		InvitedAt: sql.NullString{String: now, Valid: true}, InvitedBy: sql.NullInt64{Int64: by, Valid: by != 0}, UpdatedAt: now, ID: id,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotInvited()
	}
	if err != nil {
		return User{}, err
	}
	return FromStore(row), nil
}

// Invitation is what the accept page shows for a valid link.
type Invitation struct {
	User    User
	Expires time.Time
}

// pendingFor returns the pending user a valid token belongs to, or
// ErrLinkInvalid when the user accepted, was revoked or has another address.
func pendingFor(ctx context.Context, q *store.Queries, tok store.AccountToken) (store.User, error) {
	row, err := q.GetUser(ctx, tok.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.User{}, ErrLinkInvalid
	}
	if err != nil {
		return store.User{}, err
	}
	if !row.InvitedAt.Valid || row.DisabledAt.Valid || !strings.EqualFold(row.Email, tok.Address) {
		return store.User{}, ErrLinkInvalid
	}
	return row, nil
}

// PeekInvitation returns the invitation a link belongs to without using it up.
func (u *Users) PeekInvitation(ctx context.Context, tokens *AccountTokens, raw string) (Invitation, error) {
	q := store.New(u.DB.Reader)
	tok, err := tokens.Peek(ctx, q, PurposeInvitation, raw)
	if err != nil {
		return Invitation{}, err
	}
	row, err := pendingFor(ctx, q, tok)
	if err != nil {
		return Invitation{}, err
	}
	expires, err := time.Parse(time.RFC3339, tok.ExpiresAt)
	return Invitation{User: FromStore(row), Expires: expires}, err
}

// CheckInvitationUsername reports whether username is free, for the holder
// of a valid invitation link only.
func (u *Users) CheckInvitationUsername(ctx context.Context, tokens *AccountTokens, raw, username string) (bool, error) {
	if _, err := u.PeekInvitation(ctx, tokens, raw); err != nil {
		return false, err
	}
	username = strings.TrimSpace(username)
	if !usernameRe.MatchString(username) {
		var v apperr.Validation
		v.Add("username", "validation.username_format")
		return false, v.Err()
	}
	_, err := store.New(u.DB.Reader).GetUserByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return false, err
}

// AcceptInvitation turns a pending user into a normal account with the
// chosen username, display name and password. The link is used up only when
// everything is valid; nobody is signed in.
func (u *Users) AcceptInvitation(ctx context.Context, tokens *AccountTokens, raw, username, displayName, password string) (User, error) {
	username, displayName = strings.TrimSpace(username), strings.TrimSpace(displayName)
	var v apperr.Validation
	v.Check(!usernameRe.MatchString(username), "username", "validation.username_format")
	validateDisplayName(&v, displayName)
	code := passwordError(password)
	v.Check(code != "", "password", code)
	if err := v.Err(); err != nil {
		return User{}, err
	}
	// Check the link before the password hash, so made-up links can't occupy
	// the hash slots that sign-in needs.
	if _, err := u.PeekInvitation(ctx, tokens, raw); err != nil {
		return User{}, err
	}
	hash, err := local.HashCtx(ctx, password)
	if err != nil {
		return User{}, err
	}
	var out User
	err = u.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		tok, err := tokens.Take(ctx, q, PurposeInvitation, raw)
		if err != nil {
			return err
		}
		if _, err := pendingFor(ctx, q, tok); err != nil {
			return err
		}
		if _, err := q.GetUserByUsername(ctx, username); err == nil {
			return apperr.Conflict("user.username_taken", nil)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := clock.Timestamp(u.Clock.Now())
		row, err := q.AcceptPendingUser(ctx, store.AcceptPendingUserParams{
			Username: username, DisplayName: displayName, EmailConfirmedAt: sql.NullString{String: now, Valid: true},
			UpdatedAt: now, ID: tok.UserID,
		})
		if err != nil {
			return err
		}
		if err := q.CreateLocalIdentity(ctx, store.CreateLocalIdentityParams{
			UserID: row.ID, Subject: local.Subject(username),
			PasswordHash: sql.NullString{String: hash, Valid: true}, CreatedAt: now,
		}); err != nil {
			return err
		}
		out = FromStore(row)
		return q.DeleteUserAccountTokens(ctx, store.DeleteUserAccountTokensParams{UserID: row.ID, Purpose: PurposeInvitation})
	})
	return out, err
}
