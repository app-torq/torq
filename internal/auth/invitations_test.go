package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth/local"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

func TestPlaceholderUsername(t *testing.T) {
	for range 50 {
		p, err := placeholderUsername()
		if err != nil {
			t.Fatal(err)
		}
		if usernameRe.MatchString(p) || !strings.HasPrefix(p, placeholderPrefix) || len(p) > 32 {
			t.Fatalf("placeholder %q", p)
		}
	}
}

func TestInviteAndAccept(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-11-29")
	users := &Users{DB: d, Clock: clk}
	tokens := &AccountTokens{DB: d, Clock: clk}
	admin, err := users.Setup(ctx, NewUser{Username: "anna", DisplayName: "Anna", Password: "long-enough-pw", Locale: "en"}, Formats{})
	if err != nil {
		t.Fatal(err)
	}
	q := store.New(d.Writer)
	invite := func(email string, role Role) (User, string) {
		t.Helper()
		u, err := users.Invite(ctx, q, NewInvitation{Email: email, Role: role, Locale: "de", MFARequired: true, InvitedBy: admin.ID})
		if err != nil {
			t.Fatal(err)
		}
		raw, _, err := tokens.Issue(ctx, q, u.ID, PurposeInvitation, email)
		if err != nil {
			t.Fatal(err)
		}
		return u, raw
	}
	u, raw := invite("ben.miller@example.test", RoleMember)
	if !u.Pending || u.Username != "" || u.DisplayName != "ben.miller" || !u.EmailConfirmed || !u.MFARequired || u.InvitedBy != admin.ID {
		t.Fatalf("pending user %+v", u)
	}
	// No credentials: password sign-in can't reach the account.
	if _, err := q.GetLocalIdentityByUser(ctx, u.ID); err == nil {
		t.Fatal("pending user has an identity")
	}
	// A pending administrator doesn't count: the real one can't be demoted.
	_, _ = invite("carla@example.test", RoleAdmin)
	member := RoleMember
	if _, err := users.Update(ctx, admin.ID, UserPatch{Role: &member}); !isCode(err, "user.last_admin") {
		t.Fatalf("demote last admin: %v", err)
	}
	// Admin actions that need an accepted account.
	yes := true
	if _, err := users.Update(ctx, u.ID, UserPatch{Disabled: &yes}); !isCode(err, "user.invitation_pending") {
		t.Fatalf("disable pending: %v", err)
	}
	if err := users.ResetPassword(ctx, u.ID, "long-enough-pw"); !isCode(err, "user.invitation_pending") {
		t.Fatalf("reset pending: %v", err)
	}
	// Reset requests find nothing.
	if _, ok, _ := users.FindForReset(ctx, "ben.miller@example.test"); ok {
		t.Fatal("pending user found for reset")
	}

	// Peeking doesn't use the link; the username check needs a valid one.
	inv, err := users.PeekInvitation(ctx, tokens, raw)
	if err != nil || inv.User.ID != u.ID || !inv.Expires.Equal(clk.Now().Add(InviteTTL)) {
		t.Fatalf("peek: %+v %v", inv, err)
	}
	if free, err := users.CheckInvitationUsername(ctx, tokens, raw, "ANNA"); err != nil || free {
		t.Fatalf("taken username: %v %v", free, err)
	}
	if free, err := users.CheckInvitationUsername(ctx, tokens, raw, "ben"); err != nil || !free {
		t.Fatalf("free username: %v %v", free, err)
	}
	if _, err := users.CheckInvitationUsername(ctx, tokens, "nope", "ben"); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("check without link: %v", err)
	}

	// Invalid input and a taken username keep the link usable.
	if _, err := users.AcceptInvitation(ctx, tokens, raw, "ben", "Ben", "short"); !isCode(err, "validation.failed") {
		t.Fatalf("weak password: %v", err)
	}
	if _, err := users.AcceptInvitation(ctx, tokens, raw, "~inv-x", "Ben", "long-enough-pw"); !isCode(err, "validation.failed") {
		t.Fatalf("placeholder-like username: %v", err)
	}
	if _, err := users.AcceptInvitation(ctx, tokens, raw, "Anna", "Ben", "long-enough-pw"); !isCode(err, "user.username_taken") {
		t.Fatalf("taken: %v", err)
	}
	got, err := users.AcceptInvitation(ctx, tokens, raw, "ben", " Ben Miller ", "long-enough-pw")
	if err != nil {
		t.Fatal(err)
	}
	if got.Pending || got.Username != "ben" || got.DisplayName != "Ben Miller" || got.Prefs.Locale != "de" || !got.MFARequired {
		t.Fatalf("accepted %+v", got)
	}
	if id, err := (&local.Provider{DB: d, Clock: clk}).AuthenticatePassword(ctx, "ben", "long-enough-pw"); err != nil || id != u.ID {
		t.Fatalf("sign in after accept: %v", err)
	}
	if _, err := users.AcceptInvitation(ctx, tokens, raw, "ben2", "Ben", "long-enough-pw"); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("second use: %v", err)
	}
	if _, err := users.MarkInvited(ctx, q, u.ID, admin.ID); !isCode(err, "user.not_invited") {
		t.Fatalf("resend accepted: %v", err)
	}

	// Expiry and a replaced link.
	d2, raw2 := invite("dora@example.test", RoleMember)
	raw3, _, err := tokens.Issue(ctx, q, d2.ID, PurposeInvitation, "dora@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.PeekInvitation(ctx, tokens, raw2); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("replaced link: %v", err)
	}
	clk.Advance(InviteTTL + time.Second)
	if _, err := users.PeekInvitation(ctx, tokens, raw3); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("expired link: %v", err)
	}
}

func isCode(err error, code string) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Code == code
}
