package httpapi

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// errDeviceLinkInvalid answers every failed pairing the same way: unknown,
// used, replaced or expired code, or an account that can't sign in.
var errDeviceLinkInvalid = &apperr.Error{Status: http.StatusBadRequest, Code: "auth.device_link_invalid"}

// deviceLinkJSON is a pairing code for the mobile app; URL is what the QR
// code shows (#128).
type deviceLinkJSON struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expires_at"`
	Server    string `json:"server"`
	URL       string `json:"url"`
}

// publicServerURL is the address the app should use: TORQ_BASE_URL, or the
// address this request came in on.
func (s *Server) publicServerURL(r *http.Request) string {
	if s.Config.BaseURL != "" {
		return s.Config.BaseURL
	}
	scheme := "http"
	if auth.IsHTTPS(r, s.Config.TrustedProxies) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// mintDeviceLink issues a short-lived single-use code that signs the mobile
// app in as the caller. A new code replaces the previous one; ending the
// calling session ends the code.
func (s *Server) mintDeviceLink(w http.ResponseWriter, r *http.Request) error {
	sessionID, _ := auth.SessionIDFrom(r.Context())
	var out deviceLinkJSON
	err := s.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		raw, expires, err := s.tokens.IssueDeviceLink(r.Context(), store.New(tx), currentUser(r).ID, sessionID)
		out.Code, out.ExpiresAt = raw, clock.Timestamp(expires)
		return err
	})
	if err != nil {
		return err
	}
	out.Server = s.publicServerURL(r)
	out.URL = "torq://pair?server=" + url.QueryEscape(out.Server) + "&code=" + out.Code
	writeJSON(w, http.StatusCreated, out)
	return nil
}

// claimDeviceLink signs in with a pairing code and returns a bearer token,
// like a password sign-in with token set. The session that minted the code
// already passed any second factor, so none is asked here, and the new
// session keeps its sign-in method (local or single sign-on).
func (s *Server) claimDeviceLink(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code       string `json:"code"`
		DeviceName string `json:"device_name"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	ip := "ip:" + auth.ClientIP(r, s.Config.TrustedProxies)
	if wait := s.throttle.RetryAfter(ip); wait > 0 {
		return apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	var user auth.User
	var identityID int64
	err := s.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		q := store.New(tx)
		userID, identity, err := s.tokens.TakeDeviceLink(r.Context(), q, strings.TrimSpace(in.Code))
		if err != nil {
			return err
		}
		identityID = identity
		row, err := q.GetUser(r.Context(), userID)
		if err != nil {
			return err
		}
		user = auth.FromStore(row)
		if user.Disabled || user.Pending {
			return errDeviceLinkInvalid
		}
		return nil
	})
	if errors.Is(err, auth.ErrLinkInvalid) || errors.Is(err, errDeviceLinkInvalid) || errors.Is(err, sql.ErrNoRows) {
		s.throttle.Fail(ip)
		return errDeviceLinkInvalid
	}
	if err != nil {
		return err
	}
	user.ViaProvider = identityID != 0
	token, err := s.sessions.CreateVia(r.Context(), user.ID, identityID, r.UserAgent(), auth.ClientIP(r, s.Config.TrustedProxies), in.DeviceName)
	if err != nil {
		return err
	}
	info, err := s.instanceInfo(r.Context(), true)
	if err != nil {
		return err
	}
	out, err := s.meOut(r.Context(), user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meResponse{User: out, Instance: info, Token: token})
	return nil
}
