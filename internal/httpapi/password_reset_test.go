package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/auth/local"
	"github.com/app-torq/torq/internal/auth/mfa"
)

// resetEnv is a server with TORQ_BASE_URL and email set up, signed in as the
// administrator, with member anna whose address is confirmed.
func resetEnv(t *testing.T) (*env, *mailbox, *client) {
	t.Helper()
	e := passkeyEnv(t)
	box := withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	adm.call(http.MethodPost, "/users", map[string]any{
		"username": "anna", "display_name": "Anna", "password": testPassword, "role": "member", "email": "anna@example.test",
	}, http.StatusCreated, nil)
	return e, box, adm
}

// deliver waits for queued reset requests and sends due mail.
func deliver(e *env) {
	e.t.Helper()
	e.srv.resetJobs.Wait()
	if err := e.srv.notify.ProcessDue(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

// linkToken returns the token of the link to path in the newest mail to addr.
func linkToken(t *testing.T, box *mailbox, addr, path string) string {
	t.Helper()
	msgs := box.to(addr)
	if len(msgs) == 0 {
		t.Fatalf("no mail to %s", addr)
	}
	text := msgs[len(msgs)-1].Text
	i := strings.Index(text, path+"#")
	if i < 0 {
		t.Fatalf("no %s link in:\n%s", path, text)
	}
	return strings.Fields(text[i+len(path)+1:])[0]
}

func requestReset(e *env, ip, login string) {
	e.t.Helper()
	rec := e.clientFrom(ip).do(http.MethodPost, "/auth/password-reset", map[string]string{"login": login})
	if rec.Code != http.StatusAccepted || strings.TrimSpace(rec.Body.String()) != "{}" {
		e.t.Fatalf("request: %d %s", rec.Code, rec.Body)
	}
}

func TestPasswordReset(t *testing.T) {
	e, box, _ := resetEnv(t)
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["password_reset"] != true {
		t.Fatal("password reset not available")
	}
	sessionC := e.login("anna", testPassword)
	app := e.tokenLogin("anna", testPassword, "phone")

	// The address works in any case; the mail has a link, the log doesn't.
	requestReset(e, "10.0.0.1", "ANNA@example.test")
	deliver(e)
	if n := len(box.to("anna@example.test")); n != 1 {
		t.Fatalf("%d mails", n)
	}
	first := linkToken(t, box, "anna@example.test", "https://torq.example.org/reset-password")
	adm := e.login("marek", testPassword)
	if body := adm.do(http.MethodGet, "/settings/email/deliveries", nil).Body.String(); strings.Contains(body, first) || !strings.Contains(body, `"kind":"password_reset"`) {
		t.Fatalf("log: %s", body)
	}
	// A newer request by username replaces the link.
	requestReset(e, "10.0.0.1", "anna")
	deliver(e)
	second := linkToken(t, box, "anna@example.test", "https://torq.example.org/reset-password")
	c := e.clientFrom("10.0.0.2")
	if code := c.errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": first, "new_password": "brand-new-password"}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("replaced link: %s", code)
	}
	// A weak password keeps the link usable.
	if code := c.errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": second, "new_password": "short"}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("weak: %s", code)
	}
	rec := c.do(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": second, "new_password": "brand-new-password"})
	if rec.Code != http.StatusNoContent || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("complete: %d, cookies %v", rec.Code, rec.Result().Cookies())
	}
	if code := c.errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": second, "new_password": "brand-new-password"}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("used link: %s", code)
	}
	// Every session and app sign-in ended; the old password is gone.
	sessionC.call(http.MethodGet, "/auth/me", nil, http.StatusUnauthorized, nil)
	app.call(http.MethodGet, "/auth/me", nil, http.StatusUnauthorized, nil)
	e.client().call(http.MethodPost, "/auth/login", map[string]string{"username": "anna", "password": testPassword}, http.StatusUnauthorized, nil)
	e.login("anna", "brand-new-password")
	// The "password changed" notice went out, without a link.
	deliver(e)
	msgs := box.to("anna@example.test")
	if last := msgs[len(msgs)-1]; !strings.Contains(last.Subject, "password was changed") || strings.Contains(last.Text, "#") {
		t.Fatalf("notice %q", last.Subject)
	}

	// Links expire after 30 minutes.
	requestReset(e, "10.0.0.3", "anna")
	deliver(e)
	third := linkToken(t, box, "anna@example.test", "https://torq.example.org/reset-password")
	e.clock.Advance(auth.ResetTTL + time.Second)
	if code := e.clientFrom("10.0.0.3").errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": third, "new_password": "brand-new-password"}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("expired: %s", code)
	}
}

func TestPasswordResetKeepsSecondFactor(t *testing.T) {
	e, box, adm := resetEnv(t)
	adm.call(http.MethodPatch, "/users/1", map[string]any{"email": "marek@example.test"}, http.StatusOK, nil)
	// The own address needs confirmation first.
	deliver(e)
	confirm := linkToken(t, box, "marek@example.test", "https://torq.example.org/confirm-email")
	e.client().call(http.MethodPost, "/auth/email/confirm", map[string]string{"token": confirm}, http.StatusNoContent, nil)
	setUpTOTP(t, e, adm)
	requestReset(e, "10.0.0.1", "marek")
	deliver(e)
	token := linkToken(t, box, "marek@example.test", "https://torq.example.org/reset-password")
	e.client().call(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": token, "new_password": "brand-new-password"}, http.StatusNoContent, nil)
	if code := e.client().errorCode(http.MethodPost, "/auth/login", map[string]string{"username": "marek", "password": "brand-new-password"}, http.StatusUnauthorized); code != "auth.mfa_required" {
		t.Fatalf("sign-in after reset: %s", code)
	}
}

func TestPasswordResetRevealsNothing(t *testing.T) {
	e, box, adm := resetEnv(t)
	adm.call(http.MethodPost, "/users", map[string]any{
		"username": "ben", "display_name": "Ben", "password": testPassword, "role": "member", "email": "ben@example.test",
	}, http.StatusCreated, nil)
	adm.call(http.MethodPost, "/users", map[string]any{
		"username": "carl", "display_name": "Carl", "password": testPassword, "role": "member",
	}, http.StatusCreated, nil)
	ben := e.login("ben", testPassword)
	// ben changes his address himself: unconfirmed until he opens the link.
	ben.call(http.MethodPut, "/me/email", map[string]any{"email": "ben@other.test"}, http.StatusOK, nil)
	var users struct {
		Items []userJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/users", nil, http.StatusOK, &users)
	for _, u := range users.Items {
		if u.Username == "anna" && !u.EmailConfirmed {
			t.Fatal("address set by an administrator not confirmed")
		}
		if u.Username == "ben" && u.EmailConfirmed {
			t.Fatal("own address confirmed without link")
		}
	}
	// Disable anna; carl has no address.
	adm.call(http.MethodPatch, "/users/2", map[string]any{"disabled": true}, http.StatusOK, nil)
	deliver(e)
	before := len(box.sent)
	for i, login := range []string{"nobody", "nobody@example.test", "anna", "ben", "ben@other.test", "carl", ""} {
		requestReset(e, "10.0.1."+string(rune('1'+i)), login)
	}
	deliver(e)
	for _, m := range box.sent[before:] {
		if strings.Contains(m.Subject, "Reset") {
			t.Fatalf("reset mail to %s", m.To)
		}
	}

	// At most 3 reset mails per account and hour; the answer stays the same.
	ben.call(http.MethodPost, "/me/email/confirmation", nil, http.StatusAccepted, nil)
	deliver(e)
	e.client().call(http.MethodPost, "/auth/email/confirm", map[string]string{"token": linkToken(t, box, "ben@other.test", "https://torq.example.org/confirm-email")}, http.StatusNoContent, nil)
	ben.call(http.MethodPost, "/me/email/confirmation", nil, http.StatusNoContent, nil)
	for i := range 5 {
		requestReset(e, "10.0.2."+string(rune('1'+i)), "ben")
	}
	deliver(e)
	resets := 0
	for _, m := range box.to("ben@other.test") {
		if strings.Contains(m.Subject, "Reset") {
			resets++
		}
	}
	if resets != 3 {
		t.Fatalf("%d reset mails", resets)
	}

	// One client may ask 10 times an hour.
	for range 10 {
		requestReset(e, "10.0.3.1", "nobody")
	}
	if code := e.clientFrom("10.0.3.1").errorCode(http.MethodPost, "/auth/password-reset", map[string]string{"login": "nobody"}, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("11th: %s", code)
	}
	// Guessing links is slowed down like failed sign-ins.
	g := e.clientFrom("10.0.4.1")
	for range 5 {
		g.errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": "guess", "new_password": "brand-new-password"}, http.StatusBadRequest)
	}
	if code := g.errorCode(http.MethodPost, "/auth/email/confirm", map[string]string{"token": "guess"}, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("guessing: %s", code)
	}
}

func TestEmailConfirmation(t *testing.T) {
	e, box, adm := resetEnv(t)
	anna := e.login("anna", testPassword)
	var my myEmailJSON
	anna.call(http.MethodGet, "/me/email", nil, http.StatusOK, &my)
	if !my.Confirmed {
		t.Fatal("address set by an administrator not confirmed")
	}
	// Saving the same address (other case) keeps it confirmed.
	anna.call(http.MethodPut, "/me/email", map[string]any{"email": "Anna@example.test", "overdue": true}, http.StatusOK, &my)
	if !my.Confirmed || len(box.sent) != 0 {
		t.Fatalf("unchanged address: %+v, %d mails", my, len(box.sent))
	}
	// A new address: unconfirmed, confirmation to it, notice to the old one.
	anna.call(http.MethodPut, "/me/email", map[string]any{"email": "anna@new.test", "overdue": true}, http.StatusOK, &my)
	if my.Confirmed {
		t.Fatal("new address confirmed")
	}
	deliver(e)
	old := box.to("Anna@example.test")
	if len(old) != 1 || !strings.Contains(old[0].Subject, "address was changed") || strings.Contains(old[0].Text, "anna@new.test") {
		t.Fatalf("old address notice %+v", old)
	}
	first := linkToken(t, box, "anna@new.test", "https://torq.example.org/confirm-email")
	// Resend: limited to 3 per hour (the first mail counted).
	anna.call(http.MethodPost, "/me/email/confirmation", nil, http.StatusAccepted, nil)
	anna.call(http.MethodPost, "/me/email/confirmation", nil, http.StatusAccepted, nil)
	if code := anna.errorCode(http.MethodPost, "/me/email/confirmation", nil, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("4th: %s", code)
	}
	deliver(e)
	if code := e.client().errorCode(http.MethodPost, "/auth/email/confirm", map[string]string{"token": first}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("replaced confirmation: %s", code)
	}
	latest := linkToken(t, box, "anna@new.test", "https://torq.example.org/confirm-email")
	e.client().call(http.MethodPost, "/auth/email/confirm", map[string]string{"token": latest}, http.StatusNoContent, nil)
	anna.call(http.MethodGet, "/me/email", nil, http.StatusOK, &my)
	if !my.Confirmed {
		t.Fatal("not confirmed after link")
	}
	var me meResponse
	anna.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if !me.User.EmailConfirmed {
		t.Fatal("me.user.email_confirmed false")
	}

	// A link for an address that changed meanwhile doesn't confirm the new one.
	e.clock.Advance(time.Hour) // a new hour for the confirmation limit
	anna.call(http.MethodPut, "/me/email", map[string]any{"email": "anna@third.test"}, http.StatusOK, nil)
	deliver(e)
	stale := linkToken(t, box, "anna@third.test", "https://torq.example.org/confirm-email")
	adm.call(http.MethodPatch, "/users/2", map[string]any{"email": "anna@fourth.test"}, http.StatusOK, nil)
	if code := e.client().errorCode(http.MethodPost, "/auth/email/confirm", map[string]string{"token": stale}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("stale confirmation: %s", code)
	}

	// Test mails still reach unconfirmed addresses.
	anna.call(http.MethodPut, "/me/email", map[string]any{"email": "anna@fifth.test"}, http.StatusOK, nil)
	var res struct {
		Result emailResultJSON `json:"result"`
	}
	anna.call(http.MethodPost, "/me/email/test", nil, http.StatusOK, &res)
	if !res.Result.OK {
		t.Fatalf("test mail %+v", res.Result)
	}
}

func TestPasswordResetSwitch(t *testing.T) {
	e, box, adm := resetEnv(t)
	var got struct {
		Settings emailSettingsJSON `json:"settings"`
	}
	adm.call(http.MethodGet, "/settings/email", nil, http.StatusOK, &got)
	if !got.Settings.PasswordResetEnabled || !got.Settings.PasswordResetAvailable || !got.Settings.BaseURLSet {
		t.Fatalf("defaults %+v", got.Settings)
	}
	off := map[string]any{"password_reset_enabled": false}
	for k, v := range smtpSettings {
		off[k] = v
	}
	adm.call(http.MethodPut, "/settings/email", off, http.StatusOK, &got)
	if got.Settings.PasswordResetEnabled || got.Settings.PasswordResetAvailable {
		t.Fatalf("switched off %+v", got.Settings)
	}
	// Omitting the field keeps it.
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, &got)
	if got.Settings.PasswordResetEnabled {
		t.Fatal("switch reset by omission")
	}
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["password_reset"] != false {
		t.Fatal("still offered")
	}
	requestReset(e, "10.0.0.1", "anna")
	deliver(e)
	if len(box.sent) != 0 {
		t.Fatalf("%d mails while off", len(box.sent))
	}
	// Confirmation links don't depend on the switch (API level 33).
	if info["email_confirmation"] != true {
		t.Fatal("email confirmation off with the reset switch")
	}
	anna := e.login("anna", testPassword)
	anna.call(http.MethodPut, "/me/email", map[string]any{"email": "anna@new.test"}, http.StatusOK, nil)
	anna.call(http.MethodPost, "/me/email/confirmation", nil, http.StatusAccepted, nil)
	deliver(e)
	if n := len(box.to("anna@new.test")); n != 2 {
		t.Fatalf("%d confirmation mails while reset is off", n)
	}
}

func TestPasswordResetNeedsBaseURL(t *testing.T) {
	e := newEnv(t)
	box := withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	adm.call(http.MethodPatch, "/users/1", map[string]any{"email": "marek@example.test"}, http.StatusOK, nil)
	var got struct {
		Settings emailSettingsJSON `json:"settings"`
	}
	adm.call(http.MethodGet, "/settings/email", nil, http.StatusOK, &got)
	if got.Settings.PasswordResetAvailable || got.Settings.BaseURLSet {
		t.Fatalf("available without base URL: %+v", got.Settings)
	}
	requestReset(e, "10.0.0.1", "marek")
	deliver(e)
	if len(box.sent) != 0 {
		t.Fatalf("%d mails", len(box.sent))
	}
}

func TestPasswordResetDemo(t *testing.T) {
	e, _, _ := resetEnv(t)
	e.srv.Config.DemoMode = true
	e.srv.notify.Demo = true
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["password_reset"] != false {
		t.Fatal("offered in the demo")
	}
	for _, p := range []string{"/auth/password-reset", "/auth/password-reset/complete", "/auth/email/confirm"} {
		if code := e.client().errorCode(http.MethodPost, p, map[string]string{"login": "x", "token": "x", "new_password": "x"}, http.StatusForbidden); code != "demo.accounts_locked" {
			t.Errorf("%s: %s", p, code)
		}
	}
}

// TestMadeUpLinksDontHash: completing a reset or an invitation with a
// made-up link fails before the password is hashed, so such requests can't
// occupy the hash slots sign-in needs, and an IP gets only a few at once.
func TestMadeUpLinksDontHash(t *testing.T) {
	e, _, _ := resetEnv(t)
	before := local.HashRuns()
	c := e.clientFrom("198.51.100.30")
	if code := c.errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": "made-up", "new_password": "brand-new-password"}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("reset: %s", code)
	}
	if code := c.errorCode(http.MethodPost, "/auth/invitation/accept", map[string]string{"token": "made-up", "username": "bob", "display_name": "Bob", "password": "brand-new-password"}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("invitation: %s", code)
	}
	if n := local.HashRuns() - before; n != 0 {
		t.Fatalf("%d password hashes for made-up links", n)
	}

	// While the IP runs its share of password checks, further ones wait.
	busy := "ip:198.51.100.31"
	for range loginsPerIP {
		e.srv.loginGate.Enter(busy)
	}
	b := e.clientFrom("198.51.100.31")
	if code := b.errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": "made-up", "new_password": "brand-new-password"}, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("reset gate: %s", code)
	}
	if code := b.errorCode(http.MethodPost, "/auth/invitation/accept", map[string]string{"token": "made-up", "username": "bob", "display_name": "Bob", "password": "brand-new-password"}, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("invitation gate: %s", code)
	}
	for range loginsPerIP {
		e.srv.loginGate.Leave(busy)
	}
}

// TestCancelledResetCountsAsFailure: a client that gives up still counts
// towards the throttle, so cancelled bursts get throttled too.
func TestCancelledResetCountsAsFailure(t *testing.T) {
	e, _, _ := resetEnv(t)
	body := `{"token":"made-up","new_password":"brand-new-password"}`
	for range 5 {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/auth/password-reset/complete", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Torq-Request", "1")
		req.RemoteAddr = "198.51.100.32:1234"
		e.h.ServeHTTP(httptest.NewRecorder(), req)
	}
	if code := e.clientFrom("198.51.100.32").errorCode(http.MethodPost, "/auth/password-reset/complete", map[string]string{"token": "made-up", "new_password": "brand-new-password"}, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("after cancelled attempts: %s", code)
	}
}

// TestPasswordChangeEndsChallenges: a second-factor challenge started with
// the old password can't be completed after the password changed.
func TestPasswordChangeEndsChallenges(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	secret, _ := setUpTOTP(t, e, adm)
	id, _ := challenge(t, e, "marek", nil)
	adm.call(http.MethodPost, "/auth/password", map[string]string{"current_password": testPassword, "new_password": "brand-new-password"}, http.StatusNoContent, nil)
	code := mfa.CodeAt(secret, mfa.Step(e.clock.Now())+1)
	if got := e.client().errorCode(http.MethodPost, "/auth/mfa", map[string]any{"challenge": id, "code": code}, http.StatusUnauthorized); got != "auth.mfa_challenge_expired" {
		t.Fatalf("old challenge: %s", got)
	}
}
