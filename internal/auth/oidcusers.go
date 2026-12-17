package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth/oidc"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/store"
)

// maxUsernameTries bounds the search for a free username.
const maxUsernameTries = 100

// CreateFromIdentity creates an account for a provider identity on its first
// sign-in (#46) and returns it with the new identity's ID. roleName comes
// from the role mapping or the default role; locale is the web app's
// language. The address is kept only when the provider verified it and no
// other account uses it: it never links accounts.
func (u *Users) CreateFromIdentity(ctx context.Context, c oidc.Claims, roleName, locale string) (User, int64, error) {
	if !i18n.Supported(locale) {
		locale = "en"
	}
	var out User
	var identityID int64
	err := u.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		role, err := FindRoleByName(ctx, q, roleName)
		if err != nil {
			return err
		}
		username, err := freeUsername(ctx, q, c.UsernameCandidate())
		if err != nil {
			return err
		}
		created, err := u.create(ctx, tx, NewUser{
			Username: username, DisplayName: c.DisplayName(username), RoleID: role.ID, Locale: locale, noPassword: true,
		})
		if err != nil {
			return err
		}
		now := clock.Timestamp(u.Clock.Now())
		if email := strings.TrimSpace(c.Email); c.EmailVerified && email != "" && len(email) <= 254 {
			if _, err := q.GetUserByEmail(ctx, email); errors.Is(err, sql.ErrNoRows) {
				row, err := q.SetUserEmailAddress(ctx, store.SetUserEmailAddressParams{
					Email: email, EmailConfirmedAt: sql.NullString{String: now, Valid: true}, UpdatedAt: now, ID: created.ID,
				})
				if err != nil {
					return err
				}
				created = FromStore(row)
			} else if err != nil {
				return err
			}
		}
		if identityID, err = createIdentity(ctx, q, now, created.ID, c); err != nil {
			return err
		}
		out = created
		return nil
	})
	return out, identityID, err
}

// freeUsername returns base, or base with -2, -3, … when it is taken.
func freeUsername(ctx context.Context, q *store.Queries, base string) (string, error) {
	name := base
	for i := 2; i < maxUsernameTries+2; i++ {
		if _, err := q.GetUserByUsername(ctx, name); errors.Is(err, sql.ErrNoRows) {
			return name, nil
		} else if err != nil {
			return "", err
		}
		name = oidc.WithSuffix(base, i)
	}
	return "", apperr.Conflict("user.username_taken", nil)
}

// SyncRole gives the user the named role from the provider's groups. It
// keeps the role when the change would leave no administrator and reports
// that with kept.
func (u *Users) SyncRole(ctx context.Context, user User, roleName string) (updated User, kept bool, err error) {
	role, err := FindRoleByName(ctx, store.New(u.DB.Reader), roleName)
	if err != nil {
		return user, false, err
	}
	if role.ID == user.RoleID {
		return user, false, nil
	}
	updated, err = u.Update(ctx, user.ID, UserPatch{RoleID: &role.ID})
	if e, ok := apperr.As(err); ok && e.Code == "user.last_admin" {
		return user, true, nil
	}
	if err != nil {
		return user, false, err
	}
	updated.ViaProvider = user.ViaProvider
	return updated, false, nil
}

// CheckInvitationStart validates what the invited person chose before they
// go to the provider: a valid link, username rules and a free username.
func (u *Users) CheckInvitationStart(ctx context.Context, tokens *AccountTokens, raw, username, displayName string) error {
	username, displayName = strings.TrimSpace(username), strings.TrimSpace(displayName)
	var v apperr.Validation
	validateDisplayName(&v, displayName)
	if !usernameRe.MatchString(username) {
		v.Add("username", "validation.username_format")
	}
	if err := v.Err(); err != nil {
		return err
	}
	free, err := u.CheckInvitationUsername(ctx, tokens, raw, username)
	if err != nil {
		return err
	}
	if !free {
		return apperr.Conflict("user.username_taken", nil)
	}
	return nil
}

// AcceptInvitationWithIdentity accepts an invitation with a provider
// identity instead of a password (#46). Like AcceptInvitation it never signs
// in; the person then signs in through the provider.
func (u *Users) AcceptInvitationWithIdentity(ctx context.Context, tokens *AccountTokens, raw, username, displayName string, c oidc.Claims) (User, error) {
	username, displayName = strings.TrimSpace(username), strings.TrimSpace(displayName)
	var v apperr.Validation
	v.Check(!usernameRe.MatchString(username), "username", "validation.username_format")
	validateDisplayName(&v, displayName)
	if err := v.Err(); err != nil {
		return User{}, err
	}
	var out User
	err := u.DB.WithTx(ctx, func(tx *sql.Tx) error {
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
		if _, err := createIdentity(ctx, q, now, row.ID, c); err != nil {
			return err
		}
		out = FromStore(row)
		return q.DeleteUserAccountTokens(ctx, store.DeleteUserAccountTokensParams{UserID: row.ID, Purpose: PurposeInvitation})
	})
	return out, err
}
