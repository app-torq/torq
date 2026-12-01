package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/auth/oidc"
)

// flowCookie carries the secret that binds a started provider sign-in to the
// browser that started it, so nobody can finish their own flow in someone
// else's browser (research O5).
const flowCookie = "torq_oidc"

// oidcStartsPerIP limits how many flows one IP may start in startWindow.
const (
	oidcStartsPerIP = 30
	oidcStartWindow = 10 * time.Minute
)

type oidcInfoJSON struct {
	// Label is the operator's name for the provider, null for the
	// translated default.
	Label *string `json:"label"`
}

type oidcLinkJSON struct {
	Label       string  `json:"label"`
	LinkedAt    string  `json:"linked_at"`
	LastLoginAt *string `json:"last_login_at"`
}

func toOIDCLinkJSON(l *auth.Linked) *oidcLinkJSON {
	if l == nil {
		return nil
	}
	out := &oidcLinkJSON{Label: l.Label, LinkedAt: l.LinkedAt}
	if l.LastLoginAt != "" {
		out.LastLoginAt = &l.LastLoginAt
	}
	return out
}

// oidcInfo describes the provider for the sign-in page, or nil.
func (s *Server) oidcInfo() *oidcInfoJSON {
	if s.oidc == nil {
		return nil
	}
	out := &oidcInfoJSON{}
	if l := s.oidc.Config().Label; l != "" {
		out.Label = &l
	}
	return out
}

func errOIDCNotConfigured() error {
	return &apperr.Error{Status: http.StatusNotFound, Code: "auth.oidc_not_configured"}
}

func errOIDCUnavailable() error {
	return &apperr.Error{Status: http.StatusServiceUnavailable, Code: "auth.oidc_unavailable"}
}

// startOIDC begins a sign-in, link or invitation acceptance through the
// provider and returns where to send the browser.
func (s *Server) startOIDC(w http.ResponseWriter, r *http.Request) error {
	if s.oidc == nil {
		return errOIDCNotConfigured()
	}
	var in struct {
		Purpose     string `json:"purpose"`
		Locale      string `json:"locale"`
		Invitation  string `json:"invitation"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	ip := auth.ClientIP(r, s.Config.TrustedProxies)
	if wait := s.throttle.RetryAfter("ip:" + ip); wait > 0 {
		return apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	if ok, wait := s.oidcStarts.Allow(ip); !ok {
		return apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	if s.flows.Len() >= oidc.MaxFlows {
		return apperr.Throttled(60)
	}
	f, secret := oidc.NewFlow(in.Purpose)
	switch in.Purpose {
	case oidc.PurposeSignIn:
	case oidc.PurposeLink:
		user, sessionID, err := s.cookieSession(r)
		if err != nil {
			return err
		}
		linked, err := s.identities.Of(r.Context(), user.ID)
		if err != nil {
			return err
		}
		if linked != nil {
			return auth.ErrAlreadyLinked()
		}
		f.UserID, f.SessionID = user.ID, sessionID
	case oidc.PurposeInvitation:
		if err := s.users.CheckInvitationStart(r.Context(), s.tokens, in.Invitation, in.Username, in.DisplayName); err != nil {
			if isLinkInvalid(err) {
				s.throttle.Fail("ip:" + ip)
			}
			return err
		}
		f.InvitationToken, f.Username, f.DisplayName = in.Invitation, in.Username, in.DisplayName
	default:
		var v apperr.Validation
		v.Add("purpose", "validation.invalid_choice")
		return v.Err()
	}
	f.Locale = in.Locale
	state, err := s.flows.Put(f)
	if err != nil {
		return err
	}
	target, err := s.oidc.AuthURL(f, state)
	if err != nil {
		s.flows.Take(state)
		s.Log.Warn("oidc provider unavailable", "err", err)
		return errOIDCUnavailable()
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is configuration-driven, see secureCookies
		Name: flowCookie, Value: secret, Path: oidc.CallbackPath, MaxAge: int(oidc.FlowTTL.Seconds()),
		HttpOnly: true, Secure: s.secureCookies(r), SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"redirect_url": target})
	return nil
}

func isLinkInvalid(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Code == "auth.link_invalid"
}

// cookieSession returns the user and session of the browser's session
// cookie. Linking is for the web app, so bearer tokens don't count.
func (s *Server) cookieSession(r *http.Request) (auth.User, int64, error) {
	// A request with a bearer token isn't a browser session; the CSRF
	// header check is skipped for it, so its cookie must not count either.
	if r.Header.Get("Authorization") != "" {
		return auth.User{}, 0, apperr.Unauthenticated()
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return auth.User{}, 0, apperr.Unauthenticated()
	}
	user, sessionID, err := s.sessions.Lookup(r.Context(), c.Value, auth.ClientIP(r, s.Config.TrustedProxies))
	if errors.Is(err, auth.ErrNoSession) {
		return auth.User{}, 0, apperr.Unauthenticated()
	}
	return user, sessionID, err
}

// startPage is where a flow's failures are shown.
func startPage(f *oidc.Flow) string {
	switch f.Purpose {
	case oidc.PurposeLink:
		return "/settings/security"
	case oidc.PurposeInvitation:
		return "/accept-invitation"
	}
	// Signed out, the web app shows the sign-in page at any address.
	return "/"
}

// oidcCallback finishes a flow when the provider sends the browser back. It
// always redirects into the web app, with ?error=<code> on failure.
func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) error {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is configuration-driven, see secureCookies
		Name: flowCookie, Value: "", Path: oidc.CallbackPath, MaxAge: -1,
		HttpOnly: true, Secure: s.secureCookies(r), SameSite: http.SameSiteLaxMode,
	})
	q := r.URL.Query()
	ip := auth.ClientIP(r, s.Config.TrustedProxies)
	fail := func(f *oidc.Flow, code string, count bool) error {
		if count {
			s.throttle.Fail("ip:" + ip)
		}
		target := "/"
		if f != nil {
			target = startPage(f)
		}
		target += "?error=" + url.QueryEscape(code)
		if f != nil && f.Purpose == oidc.PurposeInvitation {
			// The accept page reads its link from the fragment.
			target += "#" + f.InvitationToken
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return nil
	}
	if s.oidc == nil {
		return fail(nil, "auth.oidc_not_configured", false)
	}
	if wait := s.throttle.RetryAfter("ip:" + ip); wait > 0 {
		return fail(nil, "auth.throttled", false)
	}
	f, ok := s.flows.Take(q.Get("state"))
	if !ok {
		s.Log.Info("oidc callback without a started flow", "ip", ip)
		return fail(nil, "auth.oidc_expired", true)
	}
	if c, err := r.Cookie(flowCookie); err != nil || !f.Bound(c.Value) {
		s.Log.Warn("oidc callback from another browser", "ip", ip, "purpose", f.Purpose)
		// Another browser: send it to the start page without the flow's
		// invitation link.
		return fail(&oidc.Flow{Purpose: f.Purpose}, "auth.oidc_failed", true)
	}
	if e := q.Get("error"); e != "" {
		if e == "access_denied" {
			return fail(f, "auth.oidc_cancelled", false)
		}
		s.Log.Warn("oidc provider returned an error", "error", e, "purpose", f.Purpose)
		return fail(f, "auth.oidc_failed", false)
	}
	claims, err := s.oidc.Exchange(r.Context(), q.Get("code"), f)
	if errors.Is(err, oidc.ErrUnavailable) {
		s.Log.Warn("oidc provider unavailable", "err", err)
		return fail(f, "auth.oidc_unavailable", false)
	}
	if err != nil {
		s.Log.Warn("oidc sign-in rejected", "err", err, "purpose", f.Purpose, "ip", ip)
		return fail(f, "auth.oidc_failed", true)
	}
	// With TORQ_OIDC_DEFAULT_ROLE=none only mapped groups may use the
	// provider, for any purpose.
	if cfg := s.oidc.Config(); cfg.GroupsRequired() {
		if _, ok := oidc.MatchRole(cfg.RoleMapping, claims.Groups); !ok {
			s.Log.Info("oidc sign-in refused: no mapped group", "issuer", claims.Issuer, "subject", claims.Subject, "purpose", f.Purpose)
			return fail(f, "auth.oidc_not_allowed", false)
		}
	}
	var target string
	switch f.Purpose {
	case oidc.PurposeLink:
		target, err = s.finishOIDCLink(r, f, claims)
	case oidc.PurposeInvitation:
		target, err = s.finishOIDCInvitation(r, f, claims)
	default:
		target, err = s.finishOIDCSignIn(w, r, f, claims)
	}
	if e, ok := apperr.As(err); ok {
		return fail(f, e.Code, false)
	}
	if err != nil {
		s.Log.Error("oidc sign-in failed", "err", err, "purpose", f.Purpose)
		return fail(f, "auth.oidc_failed", false)
	}
	// Every target is a path in the web app built here; nothing from the
	// request chooses it.
	http.Redirect(w, r, target, http.StatusSeeOther) //nolint:gosec // see above
	return nil
}

func (s *Server) finishOIDCSignIn(w http.ResponseWriter, r *http.Request, f *oidc.Flow, c oidc.Claims) (string, error) {
	ctx := r.Context()
	cfg := s.oidc.Config()
	user, identityID, found, err := s.identities.FindUser(ctx, c)
	if err != nil {
		return "", err
	}
	role, mapped := oidc.MatchRole(cfg.RoleMapping, c.Groups)
	switch {
	case !found && !cfg.AutoCreate:
		s.Log.Info("oidc sign-in without a linked account", "issuer", c.Issuer, "subject", c.Subject)
		return "", apperr.Forbidden("auth.oidc_not_linked")
	case !found:
		if !mapped {
			role = cfg.DefaultRole
		}
		user, identityID, err = s.users.CreateFromIdentity(ctx, c, role, f.Locale)
		if e, ok := apperr.As(err); ok && e.Code == "not_found" {
			s.Log.Error("oidc account not created: role not found", "role", role)
			return "", apperr.Forbidden("auth.oidc_failed")
		}
		if err != nil {
			return "", err
		}
		s.Log.Info("oidc account created", "user_id", user.ID, "role", role)
	default:
		if user.Disabled || user.Pending {
			return "", apperr.Forbidden("auth.oidc_failed")
		}
		if mapped {
			s.syncRole(ctx, &user, role)
		}
		if err := s.identities.Touch(ctx, identityID, c); err != nil {
			return "", err
		}
	}
	token, err := s.sessions.CreateVia(ctx, user.ID, identityID, r.UserAgent(), auth.ClientIP(r, s.Config.TrustedProxies), "")
	if err != nil {
		return "", err
	}
	s.setSessionCookie(w, r, token)
	s.Log.Info("oidc sign-in", "user_id", user.ID)
	return "/", nil
}

// syncRole applies the role from the provider's groups; failures keep the
// current role and are logged.
func (s *Server) syncRole(ctx context.Context, user *auth.User, role string) {
	updated, kept, err := s.users.SyncRole(ctx, *user, role)
	switch {
	case err != nil:
		s.Log.Error("oidc role mapping not applied", "user_id", user.ID, "role", role, "err", err)
	case kept:
		s.Log.Warn("oidc role mapping would remove the last administrator; role kept", "user_id", user.ID, "role", role)
	default:
		*user = updated
	}
}

func (s *Server) finishOIDCLink(r *http.Request, f *oidc.Flow, c oidc.Claims) (string, error) {
	user, sessionID, err := s.cookieSession(r)
	if err != nil || user.ID != f.UserID || sessionID != f.SessionID {
		s.Log.Warn("oidc link finished by another session", "user_id", f.UserID)
		return "", apperr.Forbidden("auth.oidc_failed")
	}
	if err := s.identities.Link(r.Context(), user.ID, c); err != nil {
		return "", err
	}
	s.Log.Info("oidc identity linked", "user_id", user.ID, "issuer", c.Issuer)
	return "/settings/security?oidc=linked", nil
}

func (s *Server) finishOIDCInvitation(r *http.Request, f *oidc.Flow, c oidc.Claims) (string, error) {
	u, err := s.users.AcceptInvitationWithIdentity(r.Context(), s.tokens, f.InvitationToken, f.Username, f.DisplayName, c)
	if err != nil {
		return "", err
	}
	s.Log.Info("oidc invitation accepted", "user_id", u.ID)
	return "/?" + url.Values{"username": {u.Username}, "accepted": {"1"}}.Encode(), nil
}

// unlinkOIDC removes the caller's own link while another way in remains.
func (s *Server) unlinkOIDC(w http.ResponseWriter, r *http.Request) error {
	if err := s.identities.Unlink(r.Context(), currentUser(r), s.Config.LocalSignInAdminsOnly); err != nil {
		return err
	}
	s.Log.Info("oidc identity unlinked", "user_id", currentUser(r).ID)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// removeUserOIDC removes a user's link (administrators).
func (s *Server) removeUserOIDC(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.identities.Remove(r.Context(), id); err != nil {
		return err
	}
	s.Log.Info("oidc identity removed by administrator", "user_id", id, "by", currentUser(r).ID)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
