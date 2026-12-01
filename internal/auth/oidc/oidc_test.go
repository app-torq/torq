package oidc_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/auth/oidc"
	"github.com/app-torq/torq/internal/auth/oidc/oidctest"
	"github.com/app-torq/torq/internal/config"
)

func setup(t *testing.T) (*oidctest.Server, *oidc.Provider) {
	t.Helper()
	fake := oidctest.New(t, "torq", "secret", "https://torq.example/api/v1/auth/oidc/callback")
	p := oidc.New(config.OIDC{Issuer: fake.Issuer(), ClientID: "torq", ClientSecret: "secret", GroupsClaim: "groups"},
		"https://torq.example", nil, time.Now)
	return fake, p
}

// run starts f at the provider and returns the code the provider sent back.
func run(t *testing.T, fake *oidctest.Server, p *oidc.Provider, f *oidc.Flow) string {
	t.Helper()
	auth, err := p.AuthURL(f, "state-1")
	if err != nil {
		t.Fatal(err)
	}
	back := fake.Approve(t, auth)
	if back.Query().Get("state") != "state-1" || back.Path != "/api/v1/auth/oidc/callback" || back.Host != "torq.example" {
		t.Fatalf("back to %s", back)
	}
	return back.Query().Get("code")
}

func TestExchange(t *testing.T) {
	fake, p := setup(t)
	fake.SetIdentity(oidctest.Identity{
		Subject:  "abc",
		IDClaims: map[string]any{"email": "anna@example.test", "email_verified": true, "name": "Anna Schmidt"},
		UserInfo: map[string]any{"preferred_username": "anna", "groups": []any{"torq-admins", 7, "x"}},
	})
	f, _ := oidc.NewFlow(oidc.PurposeSignIn)
	c, err := p.Exchange(context.Background(), run(t, fake, p, f), f)
	if err != nil {
		t.Fatal(err)
	}
	if c.Issuer != fake.Issuer() || c.Subject != "abc" || c.Email != "anna@example.test" || !c.EmailVerified ||
		c.Name != "Anna Schmidt" || c.PreferredUsername != "anna" || !slices.Equal(c.Groups, []string{"torq-admins", "x"}) {
		t.Fatalf("claims %+v", c)
	}
	// The code works once.
	if _, err := p.Exchange(context.Background(), run(t, fake, p, f), f); err != nil {
		t.Fatal(err)
	}
}

func TestExchangeRejects(t *testing.T) {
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
			fake, p := setup(t)
			fake.SetTamper(tamper)
			f, _ := oidc.NewFlow(oidc.PurposeSignIn)
			_, err := p.Exchange(context.Background(), run(t, fake, p, f), f)
			if !errors.Is(err, oidc.ErrInvalid) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestExchangeWrongVerifierAndReuse(t *testing.T) {
	fake, p := setup(t)
	f, _ := oidc.NewFlow(oidc.PurposeSignIn)
	code := run(t, fake, p, f)
	other, _ := oidc.NewFlow(oidc.PurposeSignIn)
	other.Nonce = f.Nonce
	if _, err := p.Exchange(context.Background(), code, other); !errors.Is(err, oidc.ErrInvalid) {
		t.Fatalf("wrong verifier: %v", err)
	}
	if _, err := p.Exchange(context.Background(), code, f); !errors.Is(err, oidc.ErrInvalid) {
		t.Fatalf("reused code: %v", err)
	}
}

func TestProviderDown(t *testing.T) {
	fake, p := setup(t)
	fake.SetDown(true)
	f, _ := oidc.NewFlow(oidc.PurposeSignIn)
	if _, err := p.AuthURL(f, "s"); !errors.Is(err, oidc.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
	// Remembered for a while, so the provider isn't asked again at once.
	fake.SetDown(false)
	if _, err := p.AuthURL(f, "s"); !errors.Is(err, oidc.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestProviderRecovers(t *testing.T) {
	fake := oidctest.New(t, "torq", "secret", "https://torq.example/api/v1/auth/oidc/callback")
	now := time.Now()
	clock := func() time.Time { return now }
	p := oidc.New(config.OIDC{Issuer: fake.Issuer(), ClientID: "torq", ClientSecret: "secret"}, "https://torq.example", nil, clock)
	fake.SetDown(true)
	f, _ := oidc.NewFlow(oidc.PurposeSignIn)
	if _, err := p.AuthURL(f, "s"); err == nil {
		t.Fatal("down provider worked")
	}
	fake.SetDown(false)
	now = now.Add(time.Minute)
	auth, err := p.AuthURL(f, "s")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(auth)
	if u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("nonce") != f.Nonce ||
		u.Query().Get("redirect_uri") != "https://torq.example/api/v1/auth/oidc/callback" {
		t.Fatalf("auth url %s", auth)
	}
}

func TestFlowBinding(t *testing.T) {
	f, secret := oidc.NewFlow(oidc.PurposeLink)
	if !f.Bound(secret) || f.Bound("") || f.Bound(secret+"x") {
		t.Fatal("binding")
	}
	g, _ := oidc.NewFlow(oidc.PurposeLink)
	if f.Nonce == g.Nonce || f.Verifier == g.Verifier {
		t.Fatal("flows share secrets")
	}
}

func TestFlowsExpire(t *testing.T) {
	now := time.Now()
	flows := oidc.NewFlows(func() time.Time { return now })
	f, _ := oidc.NewFlow(oidc.PurposeSignIn)
	state, _ := flows.Put(f)
	now = now.Add(oidc.FlowTTL)
	if _, ok := flows.Take(state); ok {
		t.Fatal("expired flow taken")
	}
	state, _ = flows.Put(f)
	if _, ok := flows.Take(state); !ok {
		t.Fatal("fresh flow missing")
	}
	if _, ok := flows.Take(state); ok {
		t.Fatal("flow taken twice")
	}
}

func TestClaims(t *testing.T) {
	cases := []struct {
		c        oidc.Claims
		username string
		display  string
		label    string
	}{
		{oidc.Claims{PreferredUsername: "anna.s", Name: "Anna", Email: "a@x.test"}, "anna.s", "Anna", "a@x.test"},
		{oidc.Claims{Email: "Jörg Müller@x.test", GivenName: "Jörg", FamilyName: "Müller"}, "J-rg-M-ller", "Jörg Müller", "Jörg Müller@x.test"},
		{oidc.Claims{PreferredUsername: "jo"}, "jo-user", "fallback", "jo"},
		{oidc.Claims{Subject: "s1"}, "user", "fallback", "s1"},
		{oidc.Claims{PreferredUsername: "ünï"}, "n-user", "fallback", "ünï"},
		{oidc.Claims{PreferredUsername: "a-very-long-preferred-username-from-keycloak"}, "a-very-long-preferred-username-f", "fallback", "a-very-long-preferred-username-from-keycloak"},
		{oidc.Claims{PreferredUsername: "ab" + strings.Repeat("-", 40) + "c"}, "ab-user", "fallback", "ab" + strings.Repeat("-", 40) + "c"},
	}
	for _, c := range cases {
		if got := c.c.UsernameCandidate(); got != c.username {
			t.Errorf("%+v: username %q, want %q", c.c, got, c.username)
		}
		if got := c.c.DisplayName("fallback"); got != c.display {
			t.Errorf("%+v: display %q, want %q", c.c, got, c.display)
		}
		if got := c.c.Label(); got != c.label {
			t.Errorf("%+v: label %q, want %q", c.c, got, c.label)
		}
	}
	if got := oidc.WithSuffix("a-very-long-preferred-username-f", 12); got != "a-very-long-preferred-usernam-12" || len(got) > 32 {
		t.Errorf("suffix %q", got)
	}
	if got := oidc.WithSuffix("anna", 2); got != "anna-2" {
		t.Errorf("suffix %q", got)
	}
}

func TestMatchRole(t *testing.T) {
	mapping := []config.RoleMap{{Group: "torq-admins", Role: "admin"}, {Group: "torq-mechanics", Role: "Mechanic"}}
	if r, ok := oidc.MatchRole(mapping, []string{"torq-mechanics", "torq-admins"}); !ok || r != "admin" {
		t.Fatalf("got %q %v", r, ok)
	}
	if _, ok := oidc.MatchRole(mapping, []string{"other"}); ok {
		t.Fatal("matched")
	}
	if _, ok := oidc.MatchRole(nil, []string{"torq-admins"}); ok {
		t.Fatal("matched without mapping")
	}
}

func TestFakeRefusesOtherRedirects(t *testing.T) {
	fake := oidctest.New(t, "torq", "secret", "https://torq.example/api/v1/auth/oidc/callback")
	p := oidc.New(config.OIDC{Issuer: fake.Issuer(), ClientID: "torq", ClientSecret: "secret"}, "https://elsewhere.example", nil, time.Now)
	f, _ := oidc.NewFlow(oidc.PurposeSignIn)
	auth, err := p.AuthURL(f, "s")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(auth) //nolint:noctx // test
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unregistered redirect: %d", resp.StatusCode)
	}
}
