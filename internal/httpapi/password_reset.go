package httpapi

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/store"
)

// Limits of password reset by email (#60, research P5).
const (
	resetRequestsPerIP   = 10
	resetMailsPerAccount = 3
	confirmMailsPerUser  = 3
	// resetWorkers bounds the reset requests processed at once; more are
	// dropped silently.
	resetWorkers = 4
)

// resetLimits are the in-memory counters of password reset by email.
type resetLimits struct {
	requests *auth.RateLimit // per client IP
	mails    *auth.RateLimit // reset mails per account
	confirms *auth.RateLimit // confirmation mails per account
	slots    chan struct{}
}

func newResetLimits(now func() time.Time) resetLimits {
	return resetLimits{
		requests: auth.NewRateLimit(now, resetRequestsPerIP, time.Hour),
		mails:    auth.NewRateLimit(now, resetMailsPerAccount, time.Hour),
		confirms: auth.NewRateLimit(now, confirmMailsPerUser, time.Hour),
		slots:    make(chan struct{}, resetWorkers),
	}
}

func throttledFor(wait time.Duration) error {
	return apperr.Throttled(int(math.Ceil(wait.Seconds())))
}

// requestPasswordReset answers every request the same way, before looking
// at any account, so neither the answer nor its timing tells whether an
// account exists (research P3). The work happens afterwards.
func (s *Server) requestPasswordReset(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Login string `json:"login"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if ok, wait := s.reset.requests.Allow("ip:" + auth.ClientIP(r, s.Config.TrustedProxies)); !ok {
		return throttledFor(wait)
	}
	select {
	case s.reset.slots <- struct{}{}:
		s.resetJobs.Add(1)
		ctx := context.WithoutCancel(r.Context())
		go func() {
			defer func() { <-s.reset.slots; s.resetJobs.Done() }()
			s.processResetRequest(ctx, in.Login)
		}()
	default:
	}
	writeJSON(w, http.StatusAccepted, struct{}{})
	return nil
}

func (s *Server) processResetRequest(ctx context.Context, login string) {
	cfg, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil || !s.notify.PasswordResetAvailableFrom(cfg) {
		return
	}
	user, ok, err := s.users.FindForReset(ctx, login)
	if err != nil {
		s.Log.ErrorContext(ctx, "password reset lookup", "err", err)
		return
	}
	// Only administrators use passwords when local sign-in is limited (#46).
	if !ok || (s.Config.LocalSignInAdminsOnly && !user.IsAdmin()) {
		return
	}
	if ok, _ := s.reset.mails.Allow("user:" + strconv.FormatInt(user.ID, 10)); !ok {
		return
	}
	if err := s.notify.SendPasswordReset(ctx, s.tokens, user.ID); err != nil {
		s.Log.ErrorContext(ctx, "password reset mail", "err", err)
	}
}

// completePasswordReset sets a new password with a reset link. It never
// signs in: the next sign-in still asks for the second factor.
func (s *Server) completePasswordReset(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	ip := "ip:" + auth.ClientIP(r, s.Config.TrustedProxies)
	if wait := s.throttle.RetryAfter(ip); wait > 0 {
		return throttledFor(wait)
	}
	// Like sign-in: a few password hashes per IP at a time, and a client
	// that gives up still counts as a failure.
	if !s.loginGate.Enter(ip) {
		return apperr.Throttled(1)
	}
	defer s.loginGate.Leave(ip)
	user, err := s.users.ResetWithToken(r.Context(), s.tokens, strings.TrimSpace(in.Token), in.NewPassword)
	if err == auth.ErrLinkInvalid || r.Context().Err() != nil {
		s.throttle.Fail(ip)
	}
	if err != nil {
		return err
	}
	// The forgotten password may have locked the account; the new one starts fresh.
	s.userThrottle.Succeed("user:" + strings.ToLower(user.Username))
	s.dropChallenges(user.ID)
	s.notifyPasswordChanged(r.Context(), user.ID)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// notifyPasswordChanged queues the "password changed" notice; a failure is
// logged, never returned, since the password is already changed.
func (s *Server) notifyPasswordChanged(ctx context.Context, userID int64) {
	if err := s.notify.NotifyPasswordChanged(ctx, userID); err != nil {
		s.Log.ErrorContext(ctx, "password changed notice", "err", err)
	}
}

// confirmEmail confirms an address with the link from the confirmation mail.
func (s *Server) confirmEmail(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	ip := "ip:" + auth.ClientIP(r, s.Config.TrustedProxies)
	if wait := s.throttle.RetryAfter(ip); wait > 0 {
		return throttledFor(wait)
	}
	if err := s.notify.ConfirmEmail(r.Context(), s.tokens, strings.TrimSpace(in.Token)); err != nil {
		if err == auth.ErrLinkInvalid {
			s.throttle.Fail(ip)
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
