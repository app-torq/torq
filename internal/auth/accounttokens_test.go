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
