package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth/oidc/oidctest"
	"github.com/app-torq/torq/internal/config"
)

// oidcEnv is a server with the fake provider configured; mutate adjusts the
// configuration before the server starts.
func oidcEnv(t *testing.T, mutate func(*config.Config)) (*env, *oidctest.Server) {
	t.Helper()
	fake := oidctest.New(t, "torq", "secret", "https://torq.example.org/api/v1/auth/oidc/callback")
	cfg, err := config.Load(func(k string) string {
		switch k {
		case "TORQ_DATA_DIR":
			return t.TempDir()
		case "TORQ_BASE_URL":
			return "https://torq.example.org"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.OIDC = &config.OIDC{Issuer: fake.Issuer(), ClientID: "torq", ClientSecret: "secret", DefaultRole: "member", GroupsClaim: "groups"}
	if mutate != nil {
		mutate(&cfg)
	}
	return newEnvWithConfig(t, cfg), fake
}

// oidcFlow starts a flow with body, lets the fake provider answer and
// returns where the callback sends the browser.
func (c *client) oidcFlow(fake *oidctest.Server, body map[string]any) *url.URL {
	c.e.t.Helper()
	var out struct {
		RedirectURL string `json:"redirect_url"`
	}
	c.call(http.MethodPost, "/auth/oidc/start", body, http.StatusOK, &out)
	if c.flow == nil {
		c.e.t.Fatal("no flow cookie")
	}
	return c.callback(fake.Approve(c.e.t, out.RedirectURL).RawQuery)
}

// callback calls the callback with query and returns the redirect target.
func (c *client) callback(query string) *url.URL {
	c.e.t.Helper()
	rec := c.do(http.MethodGet, "/auth/oidc/callback?"+query, nil)
	if rec.Code != http.StatusSeeOther {
		c.e.t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		c.e.t.Fatal(err)
	}
	return u
}

func oidcSignIn(c *client, fake *oidctest.Server) *url.URL {
	return c.oidcFlow(fake, map[string]any{"purpose": "sign_in", "locale": "de"})
}

func wantError(t *testing.T, u *url.URL, path, code string) {
	t.Helper()
	if u.Path != path || u.Query().Get("error") != code {
		t.Fatalf("redirect %s, want %s?error=%s", u, path, code)
	}
}

func identity(sub string, claims map[string]any) oidctest.Identity {
	return oidctest.Identity{Subject: sub, IDClaims: claims}
}

func me(c *client) userJSON {
	var out meResp
	c.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &out)
	return out.User
}

func TestOIDCNotConfigured(t *testing.T) {
	e := newEnv(t)
	if code := e.client().errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "sign_in"}, http.StatusNotFound); code != "auth.oidc_not_configured" {
		t.Fatalf("code %s", code)
	}
	wantError(t, e.client().callback("state=x&code=y"), "/", "auth.oidc_not_configured")
	adm := e.admin()
	if u := me(adm); u.OIDC != nil || !u.HasPassword {
		t.Fatalf("me %+v", u)
	}
}

func TestOIDCLinkAndSignIn(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) { c.OIDC.Label = "Authentik" })
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if o, ok := info["oidc"].(map[string]any); !ok || o["label"] != "Authentik" || info["local_sign_in"] != true {
		t.Fatalf("instance %v", info)
	}
	adm := e.admin()
	adm.call(http.MethodPost, "/users", map[string]any{"username": "anna", "display_name": "Anna", "password": testPassword}, http.StatusCreated, nil)
	anna := e.login("anna", testPassword)

	// Unknown identities can't sign in.
	fake.SetIdentity(identity("anna-sub", map[string]any{"email": "anna@id.test", "preferred_username": "anna", "name": "Anna", "groups": []string{}}))
	stranger := e.client()
	wantError(t, oidcSignIn(stranger, fake), "/", "auth.oidc_not_linked")
	if stranger.cookie != nil {
		t.Fatal("unknown identity got a session")
	}

	// Anna links it from her account settings.
	if u := anna.oidcFlow(fake, map[string]any{"purpose": "link"}); u.String() != "/settings/security?oidc=linked" {
		t.Fatalf("link went to %s", u)
	}
	if u := me(anna); u.OIDC == nil || u.OIDC.Label != "anna@id.test" || u.OIDC.LastLoginAt != nil || !u.HasPassword {
		t.Fatalf("me after link %+v", u.OIDC)
	}
	if code := anna.errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "link"}, http.StatusConflict); code != "auth.oidc_already_linked" {
		t.Fatalf("second link: %s", code)
	}
	// The identity can't be linked to another account.
	wantError(t, adm.oidcFlow(fake, map[string]any{"purpose": "link"}), "/settings/security", "auth.oidc_already_linked")

	// Signing in with it lands in Anna's account.
	browser := e.client()
	if u := oidcSignIn(browser, fake); u.String() != "/" {
		t.Fatalf("sign-in went to %s", u)
	}
	if u := me(browser); u.Username != "anna" || u.OIDC == nil || u.OIDC.LastLoginAt == nil {
		t.Fatalf("signed in as %+v", u)
	}
	var sessions struct {
		Items []sessionJSON `json:"items"`
	}
	browser.call(http.MethodGet, "/me/sessions", nil, http.StatusOK, &sessions)
	methods := map[string]int{}
	for _, s := range sessions.Items {
		methods[s.SignInMethod]++
	}
	if methods["oidc"] != 1 || methods["local"] != 1 {
		t.Fatalf("sessions %+v", sessions.Items)
	}

	// The admin list shows the link.
	var list struct {
		Items []userJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/users", nil, http.StatusOK, &list)
	for _, u := range list.Items {
		if (u.Username == "anna") != (u.OIDC != nil) || !u.HasPassword {
			t.Fatalf("list %+v", u)
		}
	}

	// Anna unlinks it; her provider session ends and the identity no longer
	// signs in.
	anna.call(http.MethodDelete, "/me/oidc", nil, http.StatusNoContent, nil)
	browser.errorCode(http.MethodGet, "/auth/me", nil, http.StatusUnauthorized)
	wantError(t, oidcSignIn(e.client(), fake), "/", "auth.oidc_not_linked")
	anna.errorCode(http.MethodDelete, "/me/oidc", nil, http.StatusNotFound)
	anna.call(http.MethodGet, "/auth/me", nil, http.StatusOK, nil)
}

func TestOIDCSkipsSecondFactor(t *testing.T) {
	e, fake := oidcEnv(t, nil)
	adm := e.admin()
	var created struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{"username": "anna", "display_name": "Anna", "password": testPassword}, http.StatusCreated, &created)
	adm.call(http.MethodPatch, "/users/"+itoa(created.User.ID), map[string]any{"mfa_required": true}, http.StatusOK, nil)
	setUpTOTP(t, e, adm)
	fake.SetIdentity(identity("admin-sub", nil))
	adm.oidcFlow(fake, map[string]any{"purpose": "link"})

	// No challenge for the administrator's TOTP.
	b := e.client()
	if u := oidcSignIn(b, fake); u.String() != "/" {
		t.Fatalf("went to %s", u)
	}
	b.call(http.MethodGet, "/vehicles", nil, http.StatusOK, nil)

	// Anna must set up a second factor after a password sign-in, but not
	// after signing in through the provider.
	anna := e.login("anna", testPassword)
	if code := anna.errorCode(http.MethodGet, "/vehicles", nil, http.StatusForbidden); code != "auth.mfa_setup_required" {
		t.Fatalf("code %s", code)
	}
	fake.SetIdentity(identity("anna-sub", nil))
	anna.oidcFlow(fake, map[string]any{"purpose": "link"})
	viaProvider := e.client()
	oidcSignIn(viaProvider, fake)
	if u := me(viaProvider); u.MFASetupRequired == nil || *u.MFASetupRequired {
		t.Fatalf("setup required %+v", u.MFASetupRequired)
	}
	viaProvider.call(http.MethodGet, "/vehicles", nil, http.StatusOK, nil)
}

func TestOIDCRefusesDisabledAccounts(t *testing.T) {
	e, fake := oidcEnv(t, nil)
	adm := e.admin()
	var created struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{"username": "anna", "display_name": "Anna", "password": testPassword}, http.StatusCreated, &created)
	anna := e.login("anna", testPassword)
	fake.SetIdentity(identity("anna-sub", nil))
	anna.oidcFlow(fake, map[string]any{"purpose": "link"})
	adm.call(http.MethodPatch, "/users/"+itoa(created.User.ID), map[string]any{"disabled": true}, http.StatusOK, nil)
	b := e.client()
	wantError(t, oidcSignIn(b, fake), "/", "auth.oidc_failed")
	if b.cookie != nil {
		t.Fatal("disabled account signed in")
	}
}

func TestOIDCRejectsTamperedCallbacks(t *testing.T) {
	cases := map[string]oidctest.Tamper{
		"issuer":    {Issuer: "https://evil.example"},
		"audience":  {Audience: "other-client"},
		"expired":   {Expired: true},
		"signature": {BadSignature: true},
		"nonce":     {Nonce: "other"},
		"no token":  {NoIDToken: true},
		"userinfo":  {UserInfoSub: "someone-else"},
	}
	for name, tamper := range cases {
		t.Run(name, func(t *testing.T) {
			e, fake := oidcEnv(t, func(c *config.Config) { c.OIDC.AutoCreate = true })
			e.admin()
			fake.SetTamper(tamper)
			b := e.client()
			wantError(t, oidcSignIn(b, fake), "/", "auth.oidc_failed")
			if b.cookie != nil {
				t.Fatal("tampered callback signed in")
			}
		})
	}
}

func TestOIDCCallbackChecks(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) { c.OIDC.AutoCreate = true })
	e.admin()
	start := func(c *client) string {
		var out struct {
			RedirectURL string `json:"redirect_url"`
		}
		c.call(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "sign_in"}, http.StatusOK, &out)
		return fake.Approve(t, out.RedirectURL).RawQuery
	}

	// Another browser can't finish the flow: no binding cookie.
	query := start(e.clientFrom("10.0.0.1"))
	attacker := e.clientFrom("10.0.0.1")
	wantError(t, attacker.callback(query), "/", "auth.oidc_failed")
	if attacker.cookie != nil {
		t.Fatal("signed in without the binding cookie")
	}

	// A wrong binding cookie fails too.
	b := e.clientFrom("10.0.0.2")
	query = start(b)
	b.flow.Value = "forged"
	wantError(t, b.callback(query), "/", "auth.oidc_failed")

	// A state is used once; a second callback finds nothing.
	b = e.clientFrom("10.0.0.3")
	query = start(b)
	flow := *b.flow
	if u := b.callback(query); u.String() != "/" {
		t.Fatalf("went to %s", u)
	}
	replay := e.clientFrom("10.0.0.3")
	replay.flow = &flow
	wantError(t, replay.callback(query), "/", "auth.oidc_expired")

	// Unknown and expired states.
	wantError(t, e.clientFrom("10.0.0.4").callback("state=nope&code=x"), "/", "auth.oidc_expired")
	b = e.clientFrom("10.0.0.5")
	query = start(b)
	e.clock.Advance(11 * 60e9)
	wantError(t, b.callback(query), "/", "auth.oidc_expired")

	// Cancelled at the provider.
	fake.SetDeny(true)
	b = e.clientFrom("10.0.0.6")
	wantError(t, oidcSignIn(b, fake), "/", "auth.oidc_cancelled")
	fake.SetDeny(false)

	// Unknown purposes are refused.
	if code := b.errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "other"}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("purpose: %s", code)
	}
	// Linking needs a session.
	if code := b.errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "link"}, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Fatalf("link without session: %s", code)
	}
}

func TestOIDCLinkNeedsTheStartingSession(t *testing.T) {
	e, fake := oidcEnv(t, nil)
	adm := e.admin()
	var out struct {
		RedirectURL string `json:"redirect_url"`
	}
	adm.call(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "link"}, http.StatusOK, &out)
	query := fake.Approve(t, out.RedirectURL).RawQuery
	// Signed out in between: the callback links nothing.
	adm.call(http.MethodPost, "/auth/logout", nil, http.StatusNoContent, nil)
	wantError(t, adm.callback(query), "/settings/security", "auth.oidc_failed")
	if u := me(e.login("marek", testPassword)); u.OIDC != nil {
		t.Fatal("linked after sign-out")
	}
}

func TestOIDCProviderDown(t *testing.T) {
	e, fake := oidcEnv(t, nil)
	fake.SetDown(true)
	if code := e.client().errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "sign_in"}, http.StatusServiceUnavailable); code != "auth.oidc_unavailable" {
		t.Fatalf("code %s", code)
	}
	// Password sign-in still works.
	e.admin()
	e.login("marek", testPassword)
}

func TestOIDCThrottle(t *testing.T) {
	e, fake := oidcEnv(t, nil)
	e.admin()
	fake.SetTamper(oidctest.Tamper{BadSignature: true})
	b := e.clientFrom("10.0.0.9")
	for range 5 {
		wantError(t, oidcSignIn(b, fake), "/", "auth.oidc_failed")
	}
	if code := b.errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "sign_in"}, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("code %s", code)
	}
	wantError(t, b.callback("state=x&code=y"), "/", "auth.throttled")
	// Other addresses aren't affected.
	fake.SetTamper(oidctest.Tamper{})
	wantError(t, oidcSignIn(e.clientFrom("10.0.0.10"), fake), "/", "auth.oidc_not_linked")
}

func TestOIDCCreatesAccounts(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) {
		c.OIDC.AutoCreate = true
		c.OIDC.RoleMapping = []config.RoleMap{{Group: "torq-admins", Role: "admin"}, {Group: "torq-viewers", Role: "Viewer"}}
	})
	adm := e.admin()
	adm.call(http.MethodPost, "/users", map[string]any{"username": "anna", "display_name": "Anna", "password": testPassword}, http.StatusCreated, nil)
	adm.call(http.MethodPut, "/me/email", map[string]any{"email": "marek@id.test"}, http.StatusOK, nil)

	fake.SetIdentity(identity("sub-1", map[string]any{
		"preferred_username": "anna", "name": "Anna Schmidt", "email": "anna.s@id.test", "email_verified": true,
	}))
	b := e.client()
	if u := oidcSignIn(b, fake); u.String() != "/" {
		t.Fatalf("went to %s", u)
	}
	u := me(b)
	if u.Username != "anna-2" || u.DisplayName != "Anna Schmidt" || u.Email != "anna.s@id.test" || !u.EmailConfirmed ||
		u.RoleBuiltinKey == nil || *u.RoleBuiltinKey != "member" || u.HasPassword || u.Locale != "de" || u.OIDC == nil {
		t.Fatalf("created %+v", u)
	}
	// Without a password there is none to change (not a 500).
	if code := b.errorCode(http.MethodPost, "/auth/password", map[string]string{"current_password": "anything-at-all", "new_password": "brand-new-password"}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("password change: %s", code)
	}
	// Created through the provider only: unlinking would lock them out.
	if code := b.errorCode(http.MethodDelete, "/me/oidc", nil, http.StatusConflict); code != "auth.oidc_last_method" {
		t.Fatalf("unlink: %s", code)
	}
	// The second sign-in finds the same account.
	again := e.client()
	oidcSignIn(again, fake)
	if me(again).ID != u.ID {
		t.Fatal("second sign-in created another account")
	}

	// Unverified or taken addresses aren't copied; groups pick the role.
	fake.SetIdentity(identity("sub-2", map[string]any{"preferred_username": "ben", "email": "ben@id.test", "groups": []string{"torq-viewers", "torq-admins"}}))
	b = e.client()
	oidcSignIn(b, fake)
	if u := me(b); u.Email != "" || u.RoleBuiltinKey == nil || *u.RoleBuiltinKey != "admin" {
		t.Fatalf("ben %+v", u)
	}
	fake.SetIdentity(identity("sub-3", map[string]any{"preferred_username": "clara", "email": "marek@id.test", "email_verified": true, "groups": "torq-viewers"}))
	b = e.client()
	oidcSignIn(b, fake)
	if u := me(b); u.Email != "" || u.RoleBuiltinKey == nil || *u.RoleBuiltinKey != "viewer" {
		t.Fatalf("clara %+v", u)
	}

	// Without a username or name the account still gets one.
	fake.SetIdentity(identity("sub-4", nil))
	b = e.client()
	oidcSignIn(b, fake)
	if u := me(b); u.Username != "user" || u.DisplayName != "user" {
		t.Fatalf("nameless %+v", u)
	}
}

func TestOIDCSyncsRoles(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) {
		c.OIDC.AutoCreate = true
		c.OIDC.RoleMapping = []config.RoleMap{{Group: "torq-admins", Role: "admin"}, {Group: "torq-members", Role: "member"}}
	})
	adm := e.admin()
	fake.SetIdentity(identity("admin-sub", map[string]any{"groups": []string{"torq-members"}}))
	adm.oidcFlow(fake, map[string]any{"purpose": "link"})

	// The only administrator isn't demoted by the mapping.
	b := e.client()
	oidcSignIn(b, fake)
	if u := me(b); u.Username != "marek" || *u.RoleBuiltinKey != "admin" {
		t.Fatalf("admin %+v", u)
	}

	// Ben is promoted and demoted with his groups; without a matching group
	// his role stays.
	fake.SetIdentity(identity("ben-sub", map[string]any{"preferred_username": "ben", "groups": []string{"torq-admins"}}))
	b = e.client()
	oidcSignIn(b, fake)
	if *me(b).RoleBuiltinKey != "admin" {
		t.Fatal("not promoted")
	}
	fake.SetIdentity(identity("ben-sub", map[string]any{"groups": []string{"torq-members"}}))
	b = e.client()
	oidcSignIn(b, fake)
	if *me(b).RoleBuiltinKey != "member" {
		t.Fatal("not demoted")
	}
	fake.SetIdentity(identity("ben-sub", map[string]any{"groups": []string{"other"}}))
	b = e.client()
	oidcSignIn(b, fake)
	if *me(b).RoleBuiltinKey != "member" {
		t.Fatal("role changed without a matching group")
	}
}

func TestOIDCMissingDefaultRole(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) {
		c.OIDC.AutoCreate = true
		c.OIDC.DefaultRole = "Deleted role"
	})
	e.admin()
	wantError(t, oidcSignIn(e.client(), fake), "/", "auth.oidc_failed")
}

func TestOIDCLocalSignInAdminsOnly(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) { c.LocalSignInAdminsOnly = true })
	adm := e.admin()
	adm.call(http.MethodPost, "/users", map[string]any{"username": "anna", "display_name": "Anna", "password": testPassword}, http.StatusCreated, nil)
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["local_sign_in"] != false {
		t.Fatalf("instance %v", info)
	}

	// Anna's correct password fails like a wrong one.
	c := e.clientFrom("10.0.1.1")
	right := c.errorCode(http.MethodPost, "/auth/login", map[string]string{"username": "anna", "password": testPassword}, http.StatusUnauthorized)
	wrong := c.errorCode(http.MethodPost, "/auth/login", map[string]string{"username": "anna", "password": "wrong-password-1"}, http.StatusUnauthorized)
	if right != "auth.invalid_credentials" || right != wrong {
		t.Fatalf("right %s, wrong %s", right, wrong)
	}
	// The administrator still signs in with the password.
	e.login("marek", testPassword)
	adm.call(http.MethodPost, "/auth/password", map[string]string{"current_password": testPassword, "new_password": testPassword + "x"}, http.StatusNoContent, nil)

	// Anna signs in through the provider and can't use passwords or
	// passkeys there.
	fake.SetIdentity(identity("anna-sub", nil))
	adm.call(http.MethodPost, "/users", map[string]any{"username": "ben", "display_name": "Ben", "password": testPassword}, http.StatusCreated, nil)
	var list struct {
		Items []userJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/users", nil, http.StatusOK, &list)
	var annaID int64
	for _, u := range list.Items {
		if u.Username == "anna" {
			annaID = u.ID
		}
	}
	// Anna can't sign in to link, so an administrator would invite her;
	// here the link is made directly.
	linkDirect(t, e, annaID, "anna-sub")
	anna := e.client()
	if u := oidcSignIn(anna, fake); u.String() != "/" {
		t.Fatalf("went to %s", u)
	}
	if code := anna.errorCode(http.MethodPost, "/auth/password", map[string]string{"current_password": testPassword, "new_password": testPassword + "y"}, http.StatusConflict); code != "auth.local_signin_disabled" {
		t.Fatalf("password change: %s", code)
	}
	if code := anna.errorCode(http.MethodPost, "/me/passkeys/options", nil, http.StatusConflict); code != "auth.local_signin_disabled" {
		t.Fatalf("passkey: %s", code)
	}
	// Her password doesn't count as another way in.
	if code := anna.errorCode(http.MethodDelete, "/me/oidc", nil, http.StatusConflict); code != "auth.oidc_last_method" {
		t.Fatalf("unlink: %s", code)
	}
}

// linkDirect links the identity to a user without the browser flow.
func linkDirect(t *testing.T, e *env, userID int64, subject string) {
	t.Helper()
	if _, err := e.db.Writer.Exec(`INSERT INTO user_identities (user_id, provider, subject, issuer, created_at) VALUES (?, 'oidc', ?, ?, 'x')`,
		userID, subject, e.cfg.OIDC.Issuer); err != nil {
		t.Fatal(err)
	}
}

func TestOIDCAdminRemovesLink(t *testing.T) {
	e, fake := oidcEnv(t, nil)
	adm := e.admin()
	var created struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{"username": "anna", "display_name": "Anna", "password": testPassword}, http.StatusCreated, &created)
	anna := e.login("anna", testPassword)
	fake.SetIdentity(identity("anna-sub", nil))
	anna.oidcFlow(fake, map[string]any{"purpose": "link"})
	viaProvider := e.client()
	oidcSignIn(viaProvider, fake)

	adm.call(http.MethodDelete, "/users/"+itoa(created.User.ID)+"/oidc", nil, http.StatusNoContent, nil)
	viaProvider.errorCode(http.MethodGet, "/auth/me", nil, http.StatusUnauthorized)
	anna.call(http.MethodGet, "/auth/me", nil, http.StatusOK, nil)
	wantError(t, oidcSignIn(e.client(), fake), "/", "auth.oidc_not_linked")
	adm.errorCode(http.MethodDelete, "/users/"+itoa(created.User.ID)+"/oidc", nil, http.StatusNotFound)
	adm.errorCode(http.MethodDelete, "/users/9999/oidc", nil, http.StatusNotFound)
}

func TestOIDCInvitation(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) { c.LocalSignInAdminsOnly = true })
	box := withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	invite(t, adm, map[string]any{"email": "ben@example.test"})
	deliver(e)
	token := linkToken(t, box, "ben@example.test", acceptURL)

	pub := e.client()
	// A password can't be chosen without local sign-in.
	if code := pub.errorCode(http.MethodPost, "/auth/invitation/accept", map[string]string{
		"token": token, "username": "ben", "display_name": "Ben", "password": testPassword,
	}, http.StatusConflict); code != "auth.local_signin_disabled" {
		t.Fatalf("password accept: %s", code)
	}
	// The choices are checked before going to the provider.
	if code := pub.errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{
		"purpose": "invitation", "invitation": token, "username": "MAREK", "display_name": "Ben",
	}, http.StatusConflict); code != "user.username_taken" {
		t.Fatalf("taken: %s", code)
	}
	if code := pub.errorCode(http.MethodPost, "/auth/oidc/start", map[string]any{
		"purpose": "invitation", "invitation": "nope", "username": "ben", "display_name": "Ben",
	}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("bad link: %s", code)
	}

	// A callback in another browser doesn't get the invitation link.
	var started struct {
		RedirectURL string `json:"redirect_url"`
	}
	pub.call(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "invitation", "invitation": token, "username": "ben", "display_name": "Ben"}, http.StatusOK, &started)
	other := e.clientFrom("10.0.0.7").callback(fake.Approve(t, started.RedirectURL).RawQuery)
	wantError(t, other, "/accept-invitation", "auth.oidc_failed")
	if other.Fragment != "" {
		t.Fatal("invitation link sent to another browser")
	}
	pub.flow = nil

	// An identity linked elsewhere leaves the invitation pending.
	fake.SetIdentity(identity("admin-sub", nil))
	adm.oidcFlow(fake, map[string]any{"purpose": "link"})
	u := pub.oidcFlow(fake, map[string]any{"purpose": "invitation", "invitation": token, "username": "ben", "display_name": "Ben"})
	wantError(t, u, "/accept-invitation", "auth.oidc_already_linked")
	if u.Fragment != token {
		t.Fatal("token not kept for the accept page")
	}

	fake.SetIdentity(identity("ben-sub", nil))
	u = pub.oidcFlow(fake, map[string]any{"purpose": "invitation", "invitation": token, "username": "ben", "display_name": "Ben Miller"})
	if u.Path != "/" || u.Query().Get("username") != "ben" || u.Query().Get("accepted") != "1" {
		t.Fatalf("accepted to %s", u)
	}
	if pub.cookie != nil {
		t.Fatal("accepting signed in")
	}
	b := e.client()
	oidcSignIn(b, fake)
	if u := me(b); u.Username != "ben" || u.DisplayName != "Ben Miller" || u.Invitation != nil || u.HasPassword {
		t.Fatalf("ben %+v", u)
	}
	// The link is used up.
	if code := pub.errorCode(http.MethodPost, "/auth/invitation", map[string]string{"token": token}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("reused: %s", code)
	}
}

func TestOIDCFlowCookieScope(t *testing.T) {
	e, _ := oidcEnv(t, nil)
	rec := e.client().do(http.MethodPost, "/auth/oidc/start", map[string]any{"purpose": "sign_in"})
	for _, c := range rec.Result().Cookies() {
		if c.Name == flowCookie {
			if c.Path != "/api/v1/auth/oidc/callback" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 600 {
				t.Fatalf("cookie %+v", c)
			}
			if strings.Contains(rec.Body.String(), c.Value) {
				t.Fatal("binding secret in the body")
			}
			return
		}
	}
	t.Fatal("no flow cookie")
}

func TestLocalSignInAdminsOnlyPasskeysAndReset(t *testing.T) {
	e, box, adm := resetEnv(t)
	adm.call(http.MethodPost, "/users", map[string]any{
		"username": "chef", "display_name": "Chef", "password": testPassword, "role": "admin", "email": "chef@example.test",
	}, http.StatusCreated, nil)
	anna := e.login("anna", testPassword)
	annaKey := newSoftKey(t, "https://torq.example.org", "torq.example.org")
	addPasskey(t, anna, annaKey)
	admKey := newSoftKey(t, "https://torq.example.org", "torq.example.org")
	addPasskey(t, adm, admKey)

	// Then the operator limits local sign-in to administrators.
	e.srv.Config.LocalSignInAdminsOnly = true
	passkeySignIn := func(k *softKey) int {
		var opts struct {
			Session string         `json:"session"`
			Options map[string]any `json:"options"`
		}
		c := e.client()
		c.call(http.MethodPost, "/auth/passkey/options", nil, http.StatusOK, &opts)
		return c.do(http.MethodPost, "/auth/passkey", map[string]any{"session": opts.Session, "credential": k.get(opts.Options)}).Code
	}
	if code := passkeySignIn(annaKey); code != http.StatusUnauthorized {
		t.Fatalf("member passkey: %d", code)
	}
	if code := passkeySignIn(admKey); code != http.StatusOK {
		t.Fatalf("admin passkey: %d", code)
	}

	requestReset(e, "10.0.2.1", "anna")
	requestReset(e, "10.0.2.2", "chef")
	deliver(e)
	if n := len(box.to("anna@example.test")); n != 0 {
		t.Fatalf("member got %d reset mails", n)
	}
	resets := 0
	for _, m := range box.to("chef@example.test") {
		if strings.Contains(m.Text, "/reset-password") {
			resets++
		}
	}
	if resets != 1 {
		t.Fatalf("admin got %d reset mails", resets)
	}
}

func TestOIDCDefaultRoleNone(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) {
		c.OIDC.AutoCreate = true
		c.OIDC.DefaultRole = "none"
		c.OIDC.RoleMapping = []config.RoleMap{{Group: "torq-admins", Role: "admin"}, {Group: "torq-members", Role: "member"}}
	})
	box := withMailbox(e)
	adm := e.admin()

	// Without a mapped group nobody gets an account.
	fake.SetIdentity(identity("charlie-sub", map[string]any{"preferred_username": "charlie", "groups": []string{"other"}}))
	b := e.client()
	wantError(t, oidcSignIn(b, fake), "/", "auth.oidc_not_allowed")
	if b.cookie != nil {
		t.Fatal("signed in without a mapped group")
	}
	var list struct {
		Items []userJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/users", nil, http.StatusOK, &list)
	if len(list.Items) != 1 {
		t.Fatalf("%d users, want only the administrator", len(list.Items))
	}
	// Nor can link it.
	wantError(t, adm.oidcFlow(fake, map[string]any{"purpose": "link"}), "/settings/security", "auth.oidc_not_allowed")

	// With a mapped group they can; leaving it ends single sign-on.
	fake.SetIdentity(identity("charlie-sub", map[string]any{"preferred_username": "charlie", "groups": []string{"torq-members"}}))
	b = e.client()
	if u := oidcSignIn(b, fake); u.String() != "/" {
		t.Fatalf("went to %s", u)
	}
	if u := me(b); u.Username != "charlie" || *u.RoleBuiltinKey != "member" {
		t.Fatalf("charlie %+v", u)
	}
	fake.SetIdentity(identity("charlie-sub", map[string]any{"groups": []string{}}))
	wantError(t, oidcSignIn(e.client(), fake), "/", "auth.oidc_not_allowed")

	// Invitations through the provider need a mapped group too.
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	invite(t, adm, map[string]any{"email": "dora@example.test"})
	deliver(e)
	token := linkToken(t, box, "dora@example.test", acceptURL)
	fake.SetIdentity(identity("dora-sub", nil))
	u := e.client().oidcFlow(fake, map[string]any{"purpose": "invitation", "invitation": token, "username": "dora", "display_name": "Dora"})
	wantError(t, u, "/accept-invitation", "auth.oidc_not_allowed")
}

// TestOIDCLinkIgnoresCookieWithBearer: a request with a bearer token skips
// the CSRF header check, so the session cookie it carries must not count.
func TestOIDCLinkIgnoresCookieWithBearer(t *testing.T) {
	e, _ := oidcEnv(t, nil)
	adm := e.admin()
	app := e.tokenLogin("marek", testPassword, "phone")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oidc/start", strings.NewReader(`{"purpose":"link"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+app.token)
	req.AddCookie(adm.cookie)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("link with bearer and cookie: %d %s", rec.Code, rec.Body)
	}
}

// TestOIDCRejectsEmptySubject: an identity without a subject can't name an
// account, so it signs in and creates nothing.
func TestOIDCRejectsEmptySubject(t *testing.T) {
	e, fake := oidcEnv(t, func(c *config.Config) { c.OIDC.AutoCreate = true })
	e.admin()
	fake.SetIdentity(identity("", map[string]any{"preferred_username": "nobody"}))
	b := e.client()
	wantError(t, oidcSignIn(b, fake), "/", "auth.oidc_failed")
	if b.cookie != nil {
		t.Fatal("signed in without a subject")
	}
}
