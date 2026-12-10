package notify

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/store"
)

// Account mail (#60): password reset, address confirmation and notices. Not
// tied to the reminder opt-ins.
const (
	KindPasswordReset   = "password_reset"
	KindEmailConfirm    = "email_confirm"
	KindPasswordChanged = "password_changed"
	KindEmailChanged    = "email_changed"
	KindInvitation      = "invitation"
)

// tokenPlaceholder stands for a link's token in stored mail bodies. The token
// itself is kept only in memory until the mail is sent (research P2), so the
// mail log never holds a working link.
const tokenPlaceholder = "@@TORQ_TOKEN@@"

// ErrResetUnavailable is returned when a reset or confirmation link can't
// be sent: email isn't ready, the public address is unknown or, for reset
// links, the administrator's switch is off.
var ErrResetUnavailable = apperr.Conflict("email.reset_unavailable", nil)

type pendingLink struct {
	token   string
	expires time.Time
}

// linkStore holds tokens of queued account mail by delivery id.
type linkStore struct {
	mu    sync.Mutex
	items map[int64]pendingLink
}

func (l *linkStore) put(id int64, p pendingLink) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.items == nil {
		l.items = map[int64]pendingLink{}
	}
	l.items[id] = p
}

func (l *linkStore) get(id int64, now time.Time) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.items[id]
	if !ok || !now.Before(p.expires) {
		return "", false
	}
	return p.token, true
}

func (l *linkStore) drop(id int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.items, id)
}

func hasLink(kind string) bool {
	return kind == KindPasswordReset || kind == KindEmailConfirm || kind == KindInvitation
}

// ErrInvitationsUnavailable is returned when an invitation can't be sent.
var ErrInvitationsUnavailable = apperr.Conflict("email.invitations_unavailable", nil)

// InvitationsAvailableFrom reports whether administrators can invite by
// email (#61): email ready and the public address known. Unlike password
// reset it doesn't depend on the reset switch.
func (s *Service) InvitationsAvailableFrom(row store.InstanceSetting) bool {
	return s.emailReady(row) && s.BaseURL != ""
}

// EmailConfirmAvailableFrom reports whether users can confirm their own
// address by link: email ready and the public address known. Unlike
// password reset it doesn't depend on the reset switch, since reminder and
// digest mail goes only to confirmed addresses.
func (s *Service) EmailConfirmAvailableFrom(row store.InstanceSetting) bool {
	return s.emailReady(row) && s.BaseURL != ""
}

// PasswordResetAvailableFrom reports whether password reset by email can be
// used: email ready, the instance's public address known (links are never
// built from request headers) and the administrator's switch on.
func (s *Service) PasswordResetAvailableFrom(row store.InstanceSetting) bool {
	return s.emailReady(row) && s.BaseURL != "" && row.PasswordResetEnabled == 1
}

// SetPasswordResetEnabled sets the administrator's switch.
func (s *Service) SetPasswordResetEnabled(ctx context.Context, on bool) error {
	return store.New(s.DB.Writer).SetPasswordResetEnabled(ctx, b2i(on))
}

// formatTime shows a moment as date and time in the recipient's date format,
// in the server's time zone.
func formatTime(loc i18n.Locale, t time.Time) string {
	t = t.Local()
	return loc.Date(t.Format(clock.DateLayout)) + " " + t.Format("15:04 MST")
}

// queueAccountMail queues an account mail to address. With a token, the
// URL's placeholder is replaced only when the mail is sent.
func (s *Service) queueAccountMail(ctx context.Context, q *store.Queries, cfg store.InstanceSetting, u store.User, address, kind string, c emailContent, link *pendingLink) error {
	id, err := s.insertAccountMail(ctx, q, cfg, u, address, kind, c)
	if err == nil && link != nil {
		s.links.put(id, *link)
	}
	return err
}

func (s *Service) insertAccountMail(ctx context.Context, q *store.Queries, cfg store.InstanceSetting, u store.User, address, kind string, c emailContent) (int64, error) {
	c.Account = true
	msg, err := s.render(c, cfg.BrandName, address, userLocale(u))
	if err != nil {
		return 0, err
	}
	now := clock.Timestamp(s.Clock.Now())
	return q.InsertEmailDelivery(ctx, store.InsertEmailDeliveryParams{
		UserID: sql.NullInt64{Int64: u.ID, Valid: true}, Address: address, Kind: kind,
		Subject: msg.Subject, TextBody: msg.Text, HtmlBody: msg.HTML, Status: deliveryStatus,
		NextAttemptAt: sql.NullString{String: now, Valid: true}, CreatedAt: now,
	})
}

func (s *Service) linkMail(ctx context.Context, tokens *auth.AccountTokens, userID int64, purpose string) error {
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cfg, err := q.GetInstanceSettings(ctx)
		if err != nil {
			return err
		}
		available := s.PasswordResetAvailableFrom(cfg)
		if purpose == auth.PurposeEmailConfirm {
			available = s.EmailConfirmAvailableFrom(cfg)
		}
		if !available {
			return ErrResetUnavailable
		}
		u, err := q.GetUser(ctx, userID)
		if err != nil {
			return err
		}
		if u.Email == "" || u.DisabledAt.Valid {
			return ErrResetUnavailable
		}
		raw, expires, err := tokens.Issue(ctx, q, u.ID, purpose, u.Email)
		if err != nil {
			return err
		}
		loc := userLocale(u)
		params := map[string]string{"username": u.Username,
			"minutes": strconv.Itoa(int(auth.ResetTTL / time.Minute)), "hours": strconv.Itoa(int(auth.ConfirmTTL / time.Hour))}
		prefix, path, kind := "email.account.reset.", "/reset-password#", KindPasswordReset
		if purpose == auth.PurposeEmailConfirm {
			prefix, path, kind = "email.account.confirm.", "/confirm-email#", KindEmailConfirm
		}
		title := loc.T(prefix+"subject", nil)
		c := emailContent{
			Subject: subject(cfg.BrandName, title), Heading: title, Intro: loc.T(prefix+"intro", params),
			Button: loc.T(prefix+"button", nil), URL: s.BaseURL + path + tokenPlaceholder, Footer: loc.T(prefix+"footer", nil),
		}
		return s.queueAccountMail(ctx, q, cfg, u, u.Email, kind, c, &pendingLink{token: raw, expires: expires})
	})
	if err == nil {
		s.Wake()
	}
	return err
}

// SendPasswordReset queues a reset link to the user's address. The caller
// has checked that the account may get one (auth.Users.FindForReset).
func (s *Service) SendPasswordReset(ctx context.Context, tokens *auth.AccountTokens, userID int64) error {
	return s.linkMail(ctx, tokens, userID, auth.PurposePasswordReset)
}

// SendEmailConfirm queues a confirmation link to the user's current address.
func (s *Service) SendEmailConfirm(ctx context.Context, tokens *auth.AccountTokens, userID int64) error {
	return s.linkMail(ctx, tokens, userID, auth.PurposeEmailConfirm)
}

// ConfirmEmail marks the address a confirmation link was sent to as
// confirmed, if it is still the account's address.
func (s *Service) ConfirmEmail(ctx context.Context, tokens *auth.AccountTokens, raw string) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		tok, err := tokens.Take(ctx, q, auth.PurposeEmailConfirm, raw)
		if err != nil {
			return err
		}
		u, err := q.GetUser(ctx, tok.UserID)
		if err != nil {
			return err
		}
		if u.DisabledAt.Valid || u.Email == "" || !strings.EqualFold(u.Email, tok.Address) {
			return auth.ErrLinkInvalid
		}
		return q.SetUserEmailConfirmed(ctx, store.SetUserEmailConfirmedParams{
			EmailConfirmedAt: sql.NullString{String: clock.Timestamp(s.Clock.Now()), Valid: true}, ID: u.ID,
		})
	})
}

// notice queues a notice without a link when email is ready.
func (s *Service) notice(ctx context.Context, u store.User, address, kind string) error {
	q := store.New(s.DB.Writer)
	cfg, err := q.GetInstanceSettings(ctx)
	if err != nil || !s.emailReady(cfg) {
		return err
	}
	loc := userLocale(u)
	prefix := "email.account." + kind + "."
	title := loc.T(prefix+"subject", nil)
	c := emailContent{
		Subject: subject(cfg.BrandName, title), Heading: title,
		Intro:  loc.T(prefix+"intro", map[string]string{"username": u.Username, "time": formatTime(loc, s.Clock.Now())}),
		Footer: loc.T(prefix+"footer", nil),
	}
	if err := s.queueAccountMail(ctx, q, cfg, u, address, kind, c, nil); err != nil {
		return err
	}
	s.Wake()
	return nil
}

// NotifyPasswordChanged tells the account's confirmed address that its
// password was changed.
func (s *Service) NotifyPasswordChanged(ctx context.Context, userID int64) error {
	u, err := store.New(s.DB.Reader).GetUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || u.Email == "" || !u.EmailConfirmedAt.Valid || u.DisabledAt.Valid {
		return err
	}
	return s.notice(ctx, u, u.Email, KindPasswordChanged)
}

// NotifyEmailChanged tells a previously confirmed address that the account
// uses another one now (without naming it).
func (s *Service) NotifyEmailChanged(ctx context.Context, userID int64, oldAddress string) error {
	u, err := store.New(s.DB.Reader).GetUser(ctx, userID)
	if err != nil || oldAddress == "" {
		return err
	}
	return s.notice(ctx, u, oldAddress, KindEmailChanged)
}

// SendInvitation issues an invitation link for a pending user and queues the
// mail inside the caller's transaction (#61); the caller calls Wake after
// committing. The link is kept before the commit so the worker never sees
// the delivery without it; after a rollback the entry is harmless, since
// every link mail sets its own entry and other kinds ignore it.
func (s *Service) SendInvitation(ctx context.Context, q *store.Queries, tokens *auth.AccountTokens, userID int64) error {
	cfg, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return err
	}
	if !s.InvitationsAvailableFrom(cfg) {
		return ErrInvitationsUnavailable
	}
	u, err := q.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if !u.InvitedAt.Valid {
		return auth.ErrNotInvited()
	}
	raw, expires, err := tokens.Issue(ctx, q, u.ID, auth.PurposeInvitation, u.Email)
	if err != nil {
		return err
	}
	instance := cfg.BrandName
	if instance == "" {
		instance = "torq"
	}
	inviter := instance
	if u.InvitedBy.Valid {
		if by, err := q.GetUser(ctx, u.InvitedBy.Int64); err == nil {
			inviter = by.DisplayName
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	loc := userLocale(u)
	const prefix = "email.account.invitation."
	title := loc.T(prefix+"subject", map[string]string{"instance": instance})
	c := emailContent{
		Subject: subject(cfg.BrandName, title), Heading: title,
		Intro:  loc.T(prefix+"intro", map[string]string{"inviter": inviter, "instance": instance, "time": formatTime(loc, expires)}),
		Button: loc.T(prefix+"button", nil), URL: s.BaseURL + "/accept-invitation#" + tokenPlaceholder,
		Footer: loc.T(prefix+"footer", nil),
	}
	return s.queueAccountMail(ctx, q, cfg, u, u.Email, KindInvitation, c, &pendingLink{token: raw, expires: expires})
}
