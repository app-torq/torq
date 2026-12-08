package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth/local"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

func TestResetWithToken(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-11-29")
	users := &Users{DB: d, Clock: clk}
	tokens := &AccountTokens{DB: d, Clock: clk}
	u, err := users.Setup(ctx, NewUser{Username: "anna", DisplayName: "Anna", Password: "long-enough-pw", Locale: "en"}, Formats{})
	if err != nil {
		t.Fatal(err)
	}
	q := store.New(d.Writer)
	if _, err := d.Writer.ExecContext(ctx, `UPDATE users SET email = 'Anna@example.test' WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	// Unconfirmed addresses get no reset.
	if _, ok, err := users.FindForReset(ctx, "anna@example.test"); err != nil || ok {
		t.Fatalf("unconfirmed found: %v %v", ok, err)
	}
	if err := q.SetUserEmailConfirmed(ctx, store.SetUserEmailConfirmedParams{EmailConfirmedAt: sql.NullString{String: clock.Timestamp(clk.Now()), Valid: true}, ID: u.ID}); err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{"anna@EXAMPLE.test", "ANNA", " anna "} {
		if got, ok, err := users.FindForReset(ctx, login); err != nil || !ok || got.ID != u.ID {
			t.Fatalf("%q: %v %v", login, ok, err)
		}
	}
	if _, ok, _ := users.FindForReset(ctx, "nobody"); ok {
		t.Fatal("unknown found")
	}

	issue := func() string {
		raw, _, err := tokens.Issue(ctx, q, u.ID, PurposePasswordReset, "Anna@example.test")
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	first := issue()
	var stored []byte
	if err := d.Reader.QueryRowContext(ctx, "SELECT token_hash FROM account_tokens").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(first))
	if !bytes.Equal(stored, sum[:]) {
		t.Fatal("stored value must be sha256(token)")
	}
	second := issue()
	invalid := func(raw string) {
		t.Helper()
		if _, err := users.ResetWithToken(ctx, tokens, raw, "another-long-pw"); !errors.Is(err, ErrLinkInvalid) {
			t.Fatalf("want link_invalid, got %v", err)
		}
	}
	invalid(first) // replaced
	invalid("")
	// A weak password doesn't use up the link.
	var appErr *apperr.Error
	if _, err := users.ResetWithToken(ctx, tokens, second, "short"); !errors.As(err, &appErr) || appErr.Code != "validation.failed" {
		t.Fatalf("weak password: %v", err)
	}
	s := &Sessions{DB: d, Clock: clk}
	if _, err := s.Create(ctx, u.ID, "ua", "127.0.0.1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := users.ResetWithToken(ctx, tokens, second, "another-long-pw"); err != nil {
		t.Fatal(err)
	}
	invalid(second) // used
	var n int
	if err := d.Reader.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions").Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d sessions left (%v)", n, err)
	}
	if id, err := (&local.Provider{DB: d, Clock: clk}).AuthenticatePassword(ctx, "anna", "another-long-pw"); err != nil || id != u.ID {
		t.Fatalf("new password: %v", err)
	}

	// Expiry, address change and disabling end a link.
	third := issue()
	clk.Advance(ResetTTL + time.Second)
	invalid(third)
	fourth := issue()
	if _, err := d.Writer.ExecContext(ctx, `UPDATE users SET email = 'other@example.test' WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	invalid(fourth)
	if _, err := d.Writer.ExecContext(ctx, `UPDATE users SET email = 'Anna@example.test', disabled_at = 'x' WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	invalid(issue())
}

func TestDeviceLinkTokens(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-12-08")
	users := &Users{DB: d, Clock: clk}
	tokens := &AccountTokens{DB: d, Clock: clk}
	u, err := users.Setup(ctx, NewUser{Username: "anna", DisplayName: "Anna", Password: "long-enough-pw", Locale: "en"}, Formats{})
	if err != nil {
		t.Fatal(err)
	}
	q := store.New(d.Writer)
	issue := func() string {
		t.Helper()
		raw, expires, err := tokens.Issue(ctx, q, u.ID, PurposeDeviceLink, "")
		if err != nil {
			t.Fatal(err)
		}
		if want := clk.Now().Add(2 * time.Minute); !expires.Equal(want) {
			t.Fatalf("expires %v, want %v", expires, want)
		}
		return raw
	}
	invalid := func(raw string) {
		t.Helper()
		if _, err := tokens.Take(ctx, q, PurposeDeviceLink, raw); !errors.Is(err, ErrLinkInvalid) {
			t.Fatalf("want link_invalid, got %v", err)
		}
	}

	first := issue()
	second := issue()
	invalid(first) // replaced
	// A device link is not a reset link and the other way round.
	if _, err := tokens.Take(ctx, q, PurposePasswordReset, second); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("other purpose: %v", err)
	}
	tok, err := tokens.Take(ctx, q, PurposeDeviceLink, second)
	if err != nil || tok.UserID != u.ID || tok.Address != "" {
		t.Fatalf("take: %+v %v", tok, err)
	}
	invalid(second) // used

	third := issue()
	clk.Advance(DeviceLinkTTL - time.Second)
	if _, err := tokens.Peek(ctx, q, PurposeDeviceLink, third); err != nil {
		t.Fatalf("still valid: %v", err)
	}
	clk.Advance(2 * time.Second)
	invalid(third) // expired
}

func TestDeviceLinkFollowsSession(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-12-08")
	users := &Users{DB: d, Clock: clk}
	tokens := &AccountTokens{DB: d, Clock: clk}
	sessions := &Sessions{DB: d, Clock: clk}
	u, err := users.Setup(ctx, NewUser{Username: "anna", DisplayName: "Anna", Password: "long-enough-pw", Locale: "en"}, Formats{})
	if err != nil {
		t.Fatal(err)
	}
	q := store.New(d.Writer)
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO user_identities (id, user_id, provider, subject, issuer, created_at) VALUES (77, ?, 'oidc', 'anna-sub', 'https://idp.example', 'x')`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.CreateVia(ctx, u.ID, 77, "ua", "127.0.0.1", ""); err != nil {
		t.Fatal(err)
	}
	var sessionID int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT id FROM sessions WHERE identity_id = 77`).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}

	raw, _, err := tokens.IssueDeviceLink(ctx, q, u.ID, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	userID, identityID, err := tokens.TakeDeviceLink(ctx, q, raw)
	if err != nil || userID != u.ID || identityID != 77 {
		t.Fatalf("take: %d %d %v", userID, identityID, err)
	}

	// Without a session the code pairs a local sign-in.
	raw, _, err = tokens.IssueDeviceLink(ctx, q, u.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if userID, identityID, err := tokens.TakeDeviceLink(ctx, q, raw); err != nil || userID != u.ID || identityID != 0 {
		t.Fatalf("take: %d %d %v", userID, identityID, err)
	}

	// Ending the session ends its code.
	raw, _, err = tokens.IssueDeviceLink(ctx, q, u.ID, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.Revoke(ctx, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tokens.TakeDeviceLink(ctx, q, raw); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("want link_invalid, got %v", err)
	}
}
