// Package oidctest is a fake OpenID Connect provider for tests: discovery,
// keys, an authorize endpoint that approves at once, token and UserInfo. Knobs
// make it answer wrongly in the ways a real attacker or a broken provider
// would.
package oidctest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// Identity is who the next approval signs in. IDClaims go into the ID token
// beside the standard claims; UserInfo is served from the UserInfo endpoint.
type Identity struct {
	Subject  string
	IDClaims map[string]any
	UserInfo map[string]any
}

// Tamper makes the next ID tokens wrong in one way.
type Tamper struct {
	Issuer       string // other issuer
	Audience     string // other audience
	Expired      bool
	BadSignature bool // signed with a key the provider doesn't publish
	Nonce        string
	NoIDToken    bool
	UserInfoSub  string // UserInfo answers for another subject
}

type grant struct {
	id        Identity
	tamper    Tamper
	nonce     string
	challenge string
	redirect  string
	used      bool
}

// Server is the fake provider.
type Server struct {
	*httptest.Server
	ClientID, ClientSecret string
	// RedirectURI is the client's only registered redirect URI; like a real
	// provider, the fake refuses any other.
	RedirectURI string

	key, otherKey *rsa.PrivateKey

	mu     sync.Mutex
	id     Identity
	tamper Tamper
	deny   bool
	down   bool
	codes  map[string]*grant
	tokens map[string]Identity
	// Authorizations counts requests to the authorize endpoint.
	Authorizations int
}

// New starts a fake provider for a client registered with redirectURI and
// stops it when t ends.
func New(t testing.TB, clientID, clientSecret, redirectURI string) *Server {
	t.Helper()
	gen := func() *rsa.PrivateKey {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	s := &Server{
		ClientID: clientID, ClientSecret: clientSecret, RedirectURI: redirectURI, key: gen(), otherKey: gen(),
		codes: map[string]*grant{}, tokens: map[string]Identity{},
		id: Identity{Subject: "user-1"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", s.discovery)
	mux.HandleFunc("GET /keys", s.keys)
	mux.HandleFunc("GET /authorize", s.authorize)
	mux.HandleFunc("POST /token", s.token)
	mux.HandleFunc("GET /userinfo", s.userinfo)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		down := s.down
		s.mu.Unlock()
		if down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

// Issuer is the provider's issuer URL.
func (s *Server) Issuer() string { return s.URL }

// SetIdentity chooses who the next approvals sign in.
func (s *Server) SetIdentity(id Identity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.id = id
}

// SetTamper makes the next approvals' tokens wrong.
func (s *Server) SetTamper(t Tamper) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tamper = t
}

// SetDeny makes the authorize endpoint answer access_denied.
func (s *Server) SetDeny(deny bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deny = deny
}

// SetDown makes every endpoint answer 503.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer": s.URL, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token",
		"userinfo_endpoint": s.URL + "/userinfo", "jwks_uri": s.URL + "/keys",
		"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"}, "code_challenge_methods_supported": []string{"S256"},
	})
}

func (s *Server) keys(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
		{Key: &s.key.PublicKey, KeyID: "k1", Algorithm: string(jose.RS256), Use: "sig"},
	}})
}

func random() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Authorizations++
	if q.Get("client_id") != s.ClientID || q.Get("redirect_uri") != s.RedirectURI || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	// Always the registered URI, never the request's.
	back, err := url.Parse(s.RedirectURI)
	if err != nil {
		http.Error(w, "bad redirect URI", http.StatusInternalServerError)
		return
	}
	v := url.Values{"state": {q.Get("state")}}
	if s.deny {
		v.Set("error", "access_denied")
	} else {
		code := random()
		s.codes[code] = &grant{id: s.id, tamper: s.tamper, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: s.RedirectURI}
		v.Set("code", code)
	}
	back.RawQuery = v.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != s.ClientID || secret != s.ClientSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	s.mu.Lock()
	g, ok := s.codes[r.PostForm.Get("code")]
	valid := ok && !g.used && g.redirect == r.PostForm.Get("redirect_uri")
	if valid {
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		valid = base64.RawURLEncoding.EncodeToString(sum[:]) == g.challenge
	}
	if ok {
		g.used = true
	}
	s.mu.Unlock()
	if !valid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	access := random()
	userinfo := g.id
	if g.tamper.UserInfoSub != "" {
		userinfo.Subject = g.tamper.UserInfoSub
	}
	s.mu.Lock()
	s.tokens[access] = userinfo
	s.mu.Unlock()
	out := map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 300}
	if !g.tamper.NoIDToken {
		out["id_token"] = s.idToken(g)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) idToken(g *grant) string {
	now := time.Now()
	claims := map[string]any{
		"iss": s.URL, "sub": g.id.Subject, "aud": s.ClientID, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"nonce": g.nonce,
	}
	for k, v := range g.id.IDClaims {
		claims[k] = v
	}
	t := g.tamper
	if t.Issuer != "" {
		claims["iss"] = t.Issuer
	}
	if t.Audience != "" {
		claims["aud"] = t.Audience
	}
	if t.Expired {
		claims["iat"], claims["exp"] = now.Add(-time.Hour).Unix(), now.Add(-30*time.Minute).Unix()
	}
	if t.Nonce != "" {
		claims["nonce"] = t.Nonce
	}
	key := s.key
	if t.BadSignature {
		key = s.otherKey
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		panic(err)
	}
	payload, _ := json.Marshal(claims)
	sig, err := signer.Sign(payload)
	if err != nil {
		panic(err)
	}
	out, err := sig.CompactSerialize()
	if err != nil {
		panic(err)
	}
	return out
}

func (s *Server) userinfo(w http.ResponseWriter, r *http.Request) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	s.mu.Lock()
	id, ok := s.tokens[h[min(len(prefix), len(h)):]]
	s.mu.Unlock()
	if len(h) <= len(prefix) || !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	out := map[string]any{"sub": id.Subject}
	for k, v := range id.UserInfo {
		out[k] = v
	}
	writeJSON(w, http.StatusOK, out)
}

// Approve follows authURL as a browser would and returns the address the
// provider sends it back to (the callback with code and state, or error).
func (s *Server) Approve(t testing.TB, authURL string) *url.URL {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(authURL) //nolint:noctx // test helper
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize: %d", resp.StatusCode)
	}
	u, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}
