package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// mintLink creates a pairing code as c.
func mintLink(c *client) deviceLinkJSON {
	c.e.t.Helper()
	var out deviceLinkJSON
	c.call(http.MethodPost, "/me/device-link", nil, http.StatusCreated, &out)
	if out.Code == "" {
		c.e.t.Fatal("no code")
	}
	return out
}

func TestDeviceLinkPairsApp(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	link := mintLink(adm)
	if want := e.clock.Now().Add(2 * time.Minute).UTC().Format(time.RFC3339); link.ExpiresAt != want {
		t.Fatalf("expires_at %q, want %q", link.ExpiresAt, want)
	}

	var out struct {
		Token string `json:"token"`
		User  struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	app := e.clientFrom("198.51.100.4")
	app.userAgent = "torq/1.0 (iOS 18)"
	app.call(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": link.Code, "device_name": "Kim's phone"}, http.StatusOK, &out)
	if out.Token == "" || out.User.Username != "marek" {
		t.Fatalf("claim: %+v", out)
	}
	if app.cookie != nil {
		t.Fatal("claim must not set the session cookie")
	}

	phone := &client{e: e, token: out.Token}
	var sessions struct {
		Items []struct {
			DeviceName string `json:"device_name"`
			Current    bool   `json:"current"`
		} `json:"items"`
	}
	phone.call(http.MethodGet, "/me/sessions", nil, http.StatusOK, &sessions)
	found := false
	for _, s := range sessions.Items {
		if s.Current && s.DeviceName == "Kim's phone" {
			found = true
		}
	}
	if !found {
		t.Fatalf("paired session not listed: %+v", sessions.Items)
	}

	// Single use.
	if code := e.client().errorCode(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": link.Code}, http.StatusBadRequest); code != "auth.device_link_invalid" {
		t.Fatalf("second claim: %q", code)
	}
}

func TestDeviceLinkInvalidCodes(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	claim := func(ip, code string) {
		t.Helper()
		if got := e.clientFrom(ip).errorCode(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": code}, http.StatusBadRequest); got != "auth.device_link_invalid" {
			t.Fatalf("code %q: got %q", code, got)
		}
	}

	// Expired.
	old := mintLink(adm)
	e.clock.Advance(2*time.Minute + time.Second)
	claim("198.51.100.1", old.Code)

	// Replaced by a newer code.
	first := mintLink(adm)
	second := mintLink(adm)
	claim("198.51.100.2", first.Code)
	e.client().call(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": second.Code}, http.StatusOK, nil)

	// Empty, unknown and over-long codes.
	claim("198.51.100.3", "")
	claim("198.51.100.3", "made-up")
	long := make([]byte, 129)
	for i := range long {
		long[i] = 'a'
	}
	claim("198.51.100.4", string(long))

	// A disabled user's code stops working.
	adm.call(http.MethodPost, "/users", map[string]string{
		"username": "kim", "display_name": "Kim", "password": testPassword, "role": "member",
	}, http.StatusCreated, nil)
	var me struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	kim := e.login("kim", testPassword)
	kim.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	kimLink := mintLink(kim)
	adm.call(http.MethodPatch, "/users/"+itoa(me.User.ID), map[string]bool{"disabled": true}, http.StatusOK, nil)
	claim("198.51.100.5", kimLink.Code)
}

func TestDeviceLinkThrottle(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	bad := e.clientFrom("198.51.100.9")
	for range 5 {
		bad.errorCode(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": "guess"}, http.StatusBadRequest)
	}
	link := mintLink(adm)
	if code := bad.errorCode(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": link.Code}, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("code %q", code)
	}
	// Other addresses are unaffected, and the throttled attempt didn't use up the code.
	e.clientFrom("203.0.113.9").call(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": link.Code}, http.StatusOK, nil)
}

func TestDeviceLinkAccess(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	if code := e.client().errorCode(http.MethodPost, "/me/device-link", nil, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Fatalf("anonymous: %q", code)
	}
	e.srv.Config.DemoMode = true
	if code := adm.errorCode(http.MethodPost, "/me/device-link", nil, http.StatusForbidden); code != accountsLocked {
		t.Fatalf("demo: %q", code)
	}
}

func TestDeviceLinkServerAddress(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	link := mintLink(adm)
	if link.Server != "http://example.com" {
		t.Fatalf("server %q", link.Server)
	}
	if want := "torq://pair?server=http%3A%2F%2Fexample.com&code=" + link.Code; link.URL != want {
		t.Fatalf("url %q, want %q", link.URL, want)
	}

	e.srv.Config.BaseURL = "https://torq.example/garage"
	link = mintLink(adm)
	if link.Server != "https://torq.example/garage" {
		t.Fatalf("server %q", link.Server)
	}
	u, err := url.Parse(link.URL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "torq" || u.Host != "pair" || u.Query().Get("server") != link.Server || u.Query().Get("code") != link.Code {
		t.Fatalf("url %q", link.URL)
	}
	if want := "torq://pair?server=https%3A%2F%2Ftorq.example%2Fgarage&code=" + link.Code; link.URL != want {
		t.Fatalf("url %q, want %q", link.URL, want)
	}
}

func TestDeviceLinkEndsWithMintingSession(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	invalid := func(code string) {
		t.Helper()
		if got := e.client().errorCode(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": code}, http.StatusBadRequest); got != "auth.device_link_invalid" {
			t.Fatalf("got %q", got)
		}
	}

	// Signing out of the session that showed the code ends the code.
	laptop := e.login("marek", testPassword)
	link := mintLink(laptop)
	laptop.call(http.MethodPost, "/auth/logout", nil, http.StatusNoContent, nil)
	invalid(link.Code)

	// So does revoking that session from another device.
	laptop = e.login("marek", testPassword)
	link = mintLink(laptop)
	var sessions struct {
		Items []struct {
			ID      int64 `json:"id"`
			Current bool  `json:"current"`
		} `json:"items"`
	}
	laptop.call(http.MethodGet, "/me/sessions", nil, http.StatusOK, &sessions)
	var id int64
	for _, s := range sessions.Items {
		if s.Current {
			id = s.ID
		}
	}
	adm.call(http.MethodDelete, "/me/sessions/"+itoa(id), nil, http.StatusNoContent, nil)
	invalid(link.Code)

	// Codes of other sessions keep working.
	e.client().call(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": mintLink(adm).Code}, http.StatusOK, nil)
}

// A code minted in a single sign-on session pairs a session that also counts
// as signed in through the provider, so it skips the second-factor setup
// just like the minting session.
func TestDeviceLinkKeepsSignInMethod(t *testing.T) {
	e, fake := oidcEnv(t, nil)
	adm := e.admin()
	var created struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{"username": "anna", "display_name": "Anna", "password": testPassword}, http.StatusCreated, &created)
	adm.call(http.MethodPatch, "/users/"+itoa(created.User.ID), map[string]any{"mfa_required": true}, http.StatusOK, nil)
	linkDirect(t, e, created.User.ID, "anna-sub")
	fake.SetIdentity(identity("anna-sub", nil))
	viaProvider := e.client()
	oidcSignIn(viaProvider, fake)
	link := mintLink(viaProvider)
	if link.Server != "https://torq.example.org" {
		t.Fatalf("server %q", link.Server)
	}

	var out struct {
		Token string `json:"token"`
		User  struct {
			MFASetupRequired *bool `json:"mfa_setup_required"`
		} `json:"user"`
	}
	e.client().call(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": link.Code, "device_name": "Anna's phone"}, http.StatusOK, &out)
	if out.User.MFASetupRequired == nil || *out.User.MFASetupRequired {
		t.Fatalf("setup required %+v", out.User.MFASetupRequired)
	}
	phone := &client{e: e, token: out.Token}
	phone.call(http.MethodGet, "/vehicles", nil, http.StatusOK, nil)
	var sessions struct {
		Items []struct {
			Current      bool   `json:"current"`
			SignInMethod string `json:"sign_in_method"`
		} `json:"items"`
	}
	phone.call(http.MethodGet, "/me/sessions", nil, http.StatusOK, &sessions)
	for _, s := range sessions.Items {
		if s.Current && s.SignInMethod != "oidc" {
			t.Fatalf("paired session signed in by %q", s.SignInMethod)
		}
	}

	// A code from a password session pairs a local session.
	local := e.login("marek", testPassword)
	e.client().call(http.MethodPost, "/auth/device-link/claim", map[string]string{"code": mintLink(local).Code}, http.StatusOK, &out)
	phone = &client{e: e, token: out.Token}
	phone.call(http.MethodGet, "/me/sessions", nil, http.StatusOK, &sessions)
	for _, s := range sessions.Items {
		if s.Current && s.SignInMethod != "local" {
			t.Fatalf("paired session signed in by %q", s.SignInMethod)
		}
	}
}

// App versions that shipped QR pairing claim without X-Torq-Request (#157).
// The claim sets no cookie, so it needs no header; a cross-site Origin is
// still refused.
func TestDeviceLinkClaimWithoutCSRFHeader(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	claim := func(code, origin string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"code": code})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/device-link/claim", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}

	link := mintLink(adm)
	if rec := claim(link.Code, "https://evil.example"); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "csrf.origin_mismatch") {
		t.Fatalf("cross-site claim: %d %s", rec.Code, rec.Body)
	}
	rec := claim(link.Code, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"token":"`) {
		t.Fatalf("claim without header: %d %s", rec.Code, rec.Body)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("claim must not set cookies")
	}
}
