package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth/oidc"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// ProviderOIDC identifies provider identities in user_identities.provider.
const ProviderOIDC = "oidc"

// ErrAlreadyLinked means the provider identity belongs to another account, or
// the account already has one.
func ErrAlreadyLinked() *apperr.Error { return apperr.Conflict("auth.oidc_already_linked", nil) }

// ErrLastMethod means removing the link would leave the account without a
// way to sign in.
func ErrLastMethod() *apperr.Error { return apperr.Conflict("auth.oidc_last_method", nil) }

// Linked describes an account's provider identity.
type Linked struct {
	ID          int64
	Label       string
	LinkedAt    string
	LastLoginAt string
}

func linkedFrom(i store.UserIdentity) *Linked {
	return &Linked{ID: i.ID, Label: i.Label, LinkedAt: i.CreatedAt, LastLoginAt: i.LastLoginAt.String}
}

// Identities links accounts to the OpenID Connect provider (#46). Provider
// identities are credentials: issuer and subject live here, never on domain
// tables (Constitution IV).
type Identities struct {
	DB    *db.DB
	Clock clock.Clock
}

// FindUser returns the account linked to the identity and the identity's ID.
func (s *Identities) FindUser(ctx context.Context, c oidc.Claims) (User, int64, bool, error) {
	row, err := store.New(s.DB.Reader).GetOIDCIdentity(ctx, store.GetOIDCIdentityParams{
		Issuer: sql.NullString{String: c.Issuer, Valid: true}, Subject: c.Subject,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, 0, false, nil
	}
	if err != nil {
		return User{}, 0, false, err
	}
	return FromStore(row.User), row.UserIdentity.ID, true, nil
}

// createIdentity links c to userID inside the caller's transaction.
func createIdentity(ctx context.Context, q *store.Queries, now string, userID int64, c oidc.Claims) (int64, error) {
	if _, err := q.GetOIDCIdentity(ctx, store.GetOIDCIdentityParams{
		Issuer: sql.NullString{String: c.Issuer, Valid: true}, Subject: c.Subject,
	}); err == nil {
		return 0, ErrAlreadyLinked()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if _, err := q.GetUserOIDCIdentity(ctx, userID); err == nil {
		return 0, ErrAlreadyLinked()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return q.CreateOIDCIdentity(ctx, store.CreateOIDCIdentityParams{
		UserID: userID, Subject: c.Subject, Issuer: sql.NullString{String: c.Issuer, Valid: true},
		Label: c.Label(), CreatedAt: now,
	})
}

// Link links the identity to userID. It fails with auth.oidc_already_linked
// when the identity belongs to someone or the account has a link already.
func (s *Identities) Link(ctx context.Context, userID int64, c oidc.Claims) error {
	if len(c.Subject) > 255 || strings.TrimSpace(c.Subject) == "" {
		return apperr.Unprocessable("auth.oidc_failed", nil)
	}
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		u, err := q.GetUser(ctx, userID)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if u.InvitedAt.Valid || u.DisabledAt.Valid {
			return apperr.NotFound()
		}
		_, err = createIdentity(ctx, q, clock.Timestamp(s.Clock.Now()), userID, c)
		return err
	})
}

// Touch records a sign-in with the identity and refreshes its label.
func (s *Identities) Touch(ctx context.Context, id int64, c oidc.Claims) error {
	return store.New(s.DB.Writer).TouchOIDCIdentity(ctx, store.TouchOIDCIdentityParams{
		Label: c.Label(), LastLoginAt: sql.NullString{String: clock.Timestamp(s.Clock.Now()), Valid: true}, ID: id,
	})
}

// Of returns the account's link, or nil.
func (s *Identities) Of(ctx context.Context, userID int64) (*Linked, error) {
	i, err := store.New(s.DB.Reader).GetUserOIDCIdentity(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return linkedFrom(i), nil
}

// All returns every link by user ID, for the user list.
func (s *Identities) All(ctx context.Context) (map[int64]*Linked, error) {
	rows, err := store.New(s.DB.Reader).ListOIDCIdentities(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]*Linked, len(rows))
	for _, r := range rows {
		out[r.UserID] = linkedFrom(r)
	}
	return out, nil
}

// HasPassword reports which users have a local password.
func (s *Identities) HasPassword(ctx context.Context) (map[int64]bool, error) {
	ids, err := store.New(s.DB.Reader).ListLocalIdentityUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// CanSignInLocally reports whether the account has a password or passkey it
// may use: always for administrators, for others only while local sign-in
// is allowed.
func CanSignInLocally(ctx context.Context, q *store.Queries, u User, adminsOnly bool) (bool, error) {
	if adminsOnly && !u.IsAdmin() {
		return false, nil
	}
	n, err := q.CountLocalIdentities(ctx, u.ID)
	if err != nil || n > 0 {
		return n > 0, err
	}
	n, err = q.CountUserPasskeys(ctx, u.ID)
	return n > 0, err
}

// Unlink removes the user's own link while another way in remains
// (auth.oidc_last_method otherwise). The sessions started through it end.
func (s *Identities) Unlink(ctx context.Context, u User, adminsOnly bool) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetUserOIDCIdentity(ctx, u.ID); errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		ok, err := CanSignInLocally(ctx, q, u, adminsOnly)
		if err != nil {
			return err
		}
		if !ok {
			return ErrLastMethod()
		}
		_, err = q.DeleteUserOIDCIdentity(ctx, u.ID)
		return err
	})
}

// Remove deletes a user's link (administrators). The sessions started
// through it end.
func (s *Identities) Remove(ctx context.Context, userID int64) error {
	n, err := store.New(s.DB.Writer).DeleteUserOIDCIdentity(ctx, userID)
	if err != nil {
		return err
	}
	if n == 0 {
		return apperr.NotFound()
	}
	return nil
}
