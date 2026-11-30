// Package oidc signs people in through the OpenID Connect provider an
// operator configured (#46): the authorization code flow with PKCE, state,
// nonce and a browser-binding cookie, and the claims torq reads. Accounts,
// links and sessions stay in internal/auth.
package oidc

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"time"

	"golang.org/x/oauth2"

	"github.com/app-torq/torq/internal/auth/mfa"
)

// FlowTTL is how long a started sign-in or link may take.
const FlowTTL = 10 * time.Minute

// MaxFlows caps the started flows kept in memory, so a flood of starts
// can't grow it without bound.
const MaxFlows = 10000

// Purposes of a flow.
const (
	PurposeSignIn     = "sign_in"
	PurposeLink       = "link"
	PurposeInvitation = "invitation"
)

// Flow is a started sign-in, link or invitation acceptance, kept until the
// provider sends the browser back.
type Flow struct {
	Purpose  string
	Nonce    string
	Verifier string
	// BindingHash is the SHA-256 of the secret in the browser's flow cookie.
	BindingHash []byte
	// UserID and SessionID started a link.
	UserID    int64
	SessionID int64
	// InvitationToken, Username and DisplayName accept an invitation.
	InvitationToken string
	Username        string
	DisplayName     string
	// Locale is the web app's language, for accounts created on sign-in.
	Locale string
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// NewFlow returns a flow with fresh nonce and PKCE verifier, and the binding
// secret for the browser's cookie, which only the flow's hash remembers.
func NewFlow(purpose string) (*Flow, string) {
	secret := random()
	sum := sha256.Sum256([]byte(secret))
	return &Flow{Purpose: purpose, Nonce: random(), Verifier: oauth2.GenerateVerifier(), BindingHash: sum[:]}, secret
}

// Bound reports whether secret, from the browser's cookie, is the flow's.
func (f *Flow) Bound(secret string) bool {
	if secret == "" {
		return false
	}
	sum := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(sum[:], f.BindingHash) == 1
}

// Flows keeps started flows by state for FlowTTL.
type Flows = mfa.Store[*Flow]

// NewFlows returns an empty flow store.
func NewFlows(now func() time.Time) *Flows {
	return mfa.NewStoreTTL[*Flow](now, FlowTTL)
}
