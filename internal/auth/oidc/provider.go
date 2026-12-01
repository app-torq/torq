package oidc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/app-torq/torq/internal/config"
)

// CallbackPath is where the provider sends the browser back, below the
// instance's public address.
const CallbackPath = "/api/v1/auth/oidc/callback"

// retryAfter is how long a failed discovery is remembered, so a provider
// that is down isn't asked on every click.
const retryAfter = 30 * time.Second

var (
	// ErrUnavailable means the provider couldn't be reached or answered with
	// a server error.
	ErrUnavailable = errors.New("oidc: provider unavailable")
	// ErrInvalid means the provider's answer failed a check: code, token,
	// signature, issuer, audience, expiry, nonce or UserInfo subject.
	ErrInvalid = errors.New("oidc: invalid response")
)

// Provider talks to the configured OpenID Connect provider. It fetches the
// discovery document on first use, not at startup, so torq starts while the
// provider is down.
type Provider struct {
	cfg      config.OIDC
	redirect string
	client   *http.Client
	now      func() time.Time

	mu       sync.Mutex
	p        *gooidc.Provider
	failedAt time.Time
}

// New returns a provider for cfg; baseURL is the instance's public address.
// client may be nil.
func New(cfg config.OIDC, baseURL string, client *http.Client, now func() time.Time) *Provider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Provider{cfg: cfg, redirect: baseURL + CallbackPath, client: client, now: now}
}

// Config returns the provider's settings.
func (p *Provider) Config() config.OIDC { return p.cfg }

// RedirectURL is the address to register at the provider.
func (p *Provider) RedirectURL() string { return p.redirect }

func (p *Provider) discover() (*gooidc.Provider, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.p != nil {
		return p.p, nil
	}
	if !p.failedAt.IsZero() && p.now().Sub(p.failedAt) < retryAfter {
		return nil, ErrUnavailable
	}
	// The provider keeps this context for fetching keys later, so it must not
	// be a request's.
	gp, err := gooidc.NewProvider(gooidc.ClientContext(context.Background(), p.client), p.cfg.Issuer)
	if err != nil {
		p.failedAt = p.now()
		return nil, fmt.Errorf("%w: discovery: %v", ErrUnavailable, err) //nolint:errorlint // one wrapped sentinel
	}
	p.p, p.failedAt = gp, time.Time{}
	return gp, nil
}

func (p *Provider) oauth(gp *gooidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID: p.cfg.ClientID, ClientSecret: p.cfg.ClientSecret, Endpoint: gp.Endpoint(), RedirectURL: p.redirect,
		Scopes: append([]string{gooidc.ScopeOpenID, "profile", "email"}, p.cfg.Scopes...),
	}
}

// AuthURL returns where to send the browser to start f, with state.
func (p *Provider) AuthURL(f *Flow, state string) (string, error) {
	gp, err := p.discover()
	if err != nil {
		return "", err
	}
	return p.oauth(gp).AuthCodeURL(state, oauth2.S256ChallengeOption(f.Verifier), gooidc.Nonce(f.Nonce)), nil
}

// Exchange redeems code for f and returns the verified identity's claims.
func (p *Provider) Exchange(ctx context.Context, code string, f *Flow) (Claims, error) {
	gp, err := p.discover()
	if err != nil {
		return Claims{}, err
	}
	ctx = gooidc.ClientContext(ctx, p.client)
	tok, err := p.oauth(gp).Exchange(ctx, code, oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return Claims{}, classify(err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return Claims{}, fmt.Errorf("%w: no id_token", ErrInvalid)
	}
	idt, err := gp.Verifier(&gooidc.Config{ClientID: p.cfg.ClientID, Now: p.now}).Verify(ctx, raw)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: id_token: %v", ErrInvalid, err) //nolint:errorlint // one wrapped sentinel
	}
	if idt.Nonce != f.Nonce {
		return Claims{}, fmt.Errorf("%w: nonce mismatch", ErrInvalid)
	}
	var fields map[string]any
	if err := idt.Claims(&fields); err != nil {
		return Claims{}, fmt.Errorf("%w: claims: %v", ErrInvalid, err) //nolint:errorlint // one wrapped sentinel
	}
	// Accounts are found by (issuer, subject): an empty or oversized subject
	// can't name one.
	if strings.TrimSpace(idt.Subject) == "" || len(idt.Subject) > 255 {
		return Claims{}, fmt.Errorf("%w: subject", ErrInvalid)
	}
	c := Claims{Issuer: idt.Issuer, Subject: idt.Subject}
	c.fill(fields, p.cfg.GroupsClaim)
	if !c.complete() && gp.UserInfoEndpoint() != "" {
		ui, err := gp.UserInfo(ctx, oauth2.StaticTokenSource(tok))
		if err != nil {
			return Claims{}, classify(err)
		}
		if ui.Subject != c.Subject {
			return Claims{}, fmt.Errorf("%w: userinfo subject mismatch", ErrInvalid)
		}
		var more map[string]any
		if err := ui.Claims(&more); err != nil {
			return Claims{}, fmt.Errorf("%w: userinfo: %v", ErrInvalid, err) //nolint:errorlint // one wrapped sentinel
		}
		c.fill(more, p.cfg.GroupsClaim)
	}
	return c, nil
}

// classify tells a provider that is down from one that refused the request.
func classify(err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) && re.Response != nil && re.Response.StatusCode < 500 {
		return fmt.Errorf("%w: %v", ErrInvalid, err) //nolint:errorlint // one wrapped sentinel
	}
	if errors.As(err, &re) {
		return fmt.Errorf("%w: %v", ErrUnavailable, err) //nolint:errorlint // one wrapped sentinel
	}
	// UserInfo reports status codes only in the message; everything that
	// isn't a RetrieveError is a transport or server problem.
	return fmt.Errorf("%w: %v", ErrUnavailable, err) //nolint:errorlint // one wrapped sentinel
}
