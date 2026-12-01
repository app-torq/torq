package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/notify"
	"github.com/app-torq/torq/internal/store"
)

// invitesPerHour limits the mails one invitation can send (#61, research I8).
const (
	invitesPerHour = 5
	inviteWindow   = time.Hour
)

// invitationJSON describes a pending invitation on a user (#61).
type invitationJSON struct {
	SentAt    string       `json:"sent_at"`
	ExpiresAt string       `json:"expires_at"`
	Expired   bool         `json:"expired"`
	InvitedBy *userRefJSON `json:"invited_by"`
}

// invitationOf renders u's invitation, or nil once it was accepted. inviter
// looks up the administrator who sent it.
func (s *Server) invitationOf(u auth.User, inviter func(int64) (auth.User, bool)) *invitationJSON {
	if !u.Pending {
		return nil
	}
	out := &invitationJSON{SentAt: u.InvitedAt}
	if expires, err := auth.InvitationExpiry(u.InvitedAt); err == nil {
		out.ExpiresAt = clock.Timestamp(expires)
		out.Expired = !s.Clock.Now().Before(expires)
	}
	if by, ok := inviter(u.InvitedBy); ok && u.InvitedBy != 0 {
		out.InvitedBy = &userRefJSON{UserID: by.ID, Username: by.Username, DisplayName: by.DisplayName}
	}
	return out
}

// inviterLookup reads inviters one at a time (single-user responses).
func (s *Server) inviterLookup(ctx context.Context) func(int64) (auth.User, bool) {
	return func(id int64) (auth.User, bool) {
		if id == 0 {
			return auth.User{}, false
		}
		u, err := s.users.Get(ctx, id)
		return u, err == nil
	}
}

func (s *Server) invitationsAvailable(ctx context.Context) (bool, error) {
	cfg, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return false, err
	}
	return !s.Config.DemoMode && s.notify.InvitationsAvailableFrom(cfg), nil
}

// allowInviteMail counts a mail against the invitation's hourly limit.
func (s *Server) allowInviteMail(id int64) error {
	if ok, wait := s.invites.Allow("invite:" + strconv.FormatInt(id, 10)); !ok {
		return throttledFor(wait)
	}
	return nil
}

// inviteUser creates a pending user and mails the invitation, all in one
// transaction so no half-made invitation is left behind.
func (s *Server) inviteUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email       string           `json:"email"`
		RoleID      int64            `json:"role_id"`
		Role        string           `json:"role"`
		MFARequired bool             `json:"mfa_required"`
		Locale      string           `json:"locale"`
		Vehicles    []assignmentJSON `json:"vehicles"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email == "" {
		var v apperr.Validation
		v.Add("email", "validation.required")
		return v.Err()
	}
	if err := s.notify.CheckUserAddress(r.Context(), 0, in.Email); err != nil {
		return err
	}
	if ok, err := s.invitationsAvailable(r.Context()); err != nil {
		return err
	} else if !ok {
		return notify.ErrInvitationsUnavailable
	}
	if in.Locale == "" {
		in.Locale = currentUser(r).Prefs.Locale
	}
	items := make([]auth.Assignment, 0, len(in.Vehicles))
	for _, it := range in.Vehicles {
		items = append(items, auth.Assignment{VehicleID: it.VehicleID, Level: it.Level})
	}
	var user auth.User
	err := s.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		q := store.New(tx)
		var err error
		user, err = s.users.Invite(r.Context(), q, auth.NewInvitation{
			Email: in.Email, RoleID: in.RoleID, Role: auth.Role(in.Role), MFARequired: in.MFARequired,
			Locale: in.Locale, InvitedBy: currentUser(r).ID,
		})
		if err != nil {
			return err
		}
		if len(items) > 0 {
			if err := auth.SetVehicleAccessTx(r.Context(), q, clock.Timestamp(s.Clock.Now()), user.ID, items); err != nil {
				return err
			}
		}
		return s.notify.SendInvitation(r.Context(), q, s.tokens, user.ID)
	})
	if err != nil {
		return err
	}
	s.notify.Wake()
	_ = s.allowInviteMail(user.ID) // the first mail counts towards the limit
	out, err := s.userOut(r, user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]userJSON{"user": out})
	return nil
}

// reinvite issues a new link for a pending user and mails it; earlier links
// stop working.
func (s *Server) reinvite(ctx context.Context, id, by int64) (auth.User, error) {
	var user auth.User
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		var err error
		if user, err = s.users.MarkInvited(ctx, q, id, by); err != nil {
			return err
		}
		return s.notify.SendInvitation(ctx, q, s.tokens, id)
	})
	if err == nil {
		s.notify.Wake()
	}
	return user, err
}

// pendingUser returns the user with the id in the path, which must still be
// pending.
func (s *Server) pendingUser(r *http.Request) (auth.User, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return auth.User{}, err
	}
	u, err := s.users.Get(r.Context(), id)
	if err != nil {
		return auth.User{}, err
	}
	if !u.Pending {
		return auth.User{}, auth.ErrNotInvited()
	}
	return u, nil
}

func (s *Server) resendInvitation(w http.ResponseWriter, r *http.Request) error {
	u, err := s.pendingUser(r)
	if err != nil {
		return err
	}
	if ok, err := s.invitationsAvailable(r.Context()); err != nil {
		return err
	} else if !ok {
		return notify.ErrInvitationsUnavailable
	}
	if err := s.allowInviteMail(u.ID); err != nil {
		return err
	}
	user, err := s.reinvite(r.Context(), u.ID, currentUser(r).ID)
	if err != nil {
		return err
	}
	out, err := s.userOut(r, user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, map[string]userJSON{"user": out})
	return nil
}

func (s *Server) revokeInvitation(w http.ResponseWriter, r *http.Request) error {
	u, err := s.pendingUser(r)
	if err != nil {
		return err
	}
	if err := s.users.Delete(r.Context(), currentUser(r).ID, u.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// changePendingAddress moves an invitation to another address: the old link
// stops working and a new invitation goes to the new address. The old
// address gets no "address changed" notice, since nobody accepted there.
func (s *Server) changePendingAddress(ctx context.Context, u auth.User, email string, by int64) error {
	if strings.EqualFold(strings.TrimSpace(email), u.Email) {
		return nil
	}
	if strings.TrimSpace(email) == "" {
		var v apperr.Validation
		v.Add("email", "validation.required")
		return v.Err()
	}
	if err := s.notify.CheckUserAddress(ctx, u.ID, email); err != nil {
		return err
	}
	if ok, err := s.invitationsAvailable(ctx); err != nil {
		return err
	} else if !ok {
		return notify.ErrInvitationsUnavailable
	}
	if err := s.allowInviteMail(u.ID); err != nil {
		return err
	}
	if _, err := s.notify.SetUserAddress(ctx, u.ID, email, true); err != nil {
		return err
	}
	_, err := s.reinvite(ctx, u.ID, by)
	return err
}

// ---- Public: the page the invitation link opens ----

// invitationLink runs fn for a link, slowing down clients that try invalid
// ones like failed sign-ins.
func (s *Server) invitationLink(r *http.Request, fn func() error) error {
	ip := "ip:" + auth.ClientIP(r, s.Config.TrustedProxies)
	if wait := s.throttle.RetryAfter(ip); wait > 0 {
		return throttledFor(wait)
	}
	// Accepting hashes a password: a few at a time per IP, as for sign-in.
	if !s.loginGate.Enter(ip) {
		return apperr.Throttled(1)
	}
	defer s.loginGate.Leave(ip)
	err := fn()
	if err == auth.ErrLinkInvalid || r.Context().Err() != nil {
		s.throttle.Fail(ip)
	}
	return err
}

func (s *Server) peekInvitation(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	return s.invitationLink(r, func() error {
		inv, err := s.users.PeekInvitation(r.Context(), s.tokens, strings.TrimSpace(in.Token))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"email": inv.User.Email, "display_name": inv.User.DisplayName, "expires_at": inv.Expires.UTC().Format(time.RFC3339),
		})
		return nil
	})
}

func (s *Server) checkInvitationUsername(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token    string `json:"token"`
		Username string `json:"username"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	return s.invitationLink(r, func() error {
		free, err := s.users.CheckInvitationUsername(r.Context(), s.tokens, strings.TrimSpace(in.Token), in.Username)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]bool{"available": free})
		return nil
	})
}

// acceptInvitation sets up the account. It never signs in: the person signs
// in on the sign-in page, where second factors apply as usual.
func (s *Server) acceptInvitation(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token       string `json:"token"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	// Without local sign-in, invited people link the provider instead (#46).
	if s.Config.LocalSignInAdminsOnly {
		return apperr.Conflict("auth.local_signin_disabled", nil)
	}
	return s.invitationLink(r, func() error {
		u, err := s.users.AcceptInvitation(r.Context(), s.tokens, strings.TrimSpace(in.Token), in.Username, in.DisplayName, in.Password)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]string{"username": u.Username})
		return nil
	})
}
