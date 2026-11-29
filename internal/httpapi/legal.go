package httpapi

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
)

// Limits for the legal links (#59); the URL length matches the column check.
const (
	maxLegalURL   = 500
	maxLegalLabel = 40
	maxLegalExtra = 5
)

// The demo always shows the project's own pages, whatever is stored.
const (
	demoLegalNotice   = "https://www.torq-app.tech/impressum/"
	demoPrivacyPolicy = "https://www.torq-app.tech/datenschutz/"
)

// legalLinkJSON is one extra footer link.
type legalLinkJSON struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// legalSettingsJSON is the administrator's view and the PATCH body: empty
// strings for addresses that aren't set.
type legalSettingsJSON struct {
	Enabled          bool            `json:"enabled"`
	LegalNoticeURL   string          `json:"legal_notice_url"`
	PrivacyPolicyURL string          `json:"privacy_policy_url"`
	Links            []legalLinkJSON `json:"links"`
}

// legalInfoJSON is what every visitor gets in the instance information when
// the links are on.
type legalInfoJSON struct {
	LegalNoticeURL   *string         `json:"legal_notice_url"`
	PrivacyPolicyURL *string         `json:"privacy_policy_url"`
	Links            []legalLinkJSON `json:"links"`
}

func (s *Server) legalSettings(c store.InstanceSetting) legalSettingsJSON {
	if s.Config.DemoMode {
		return legalSettingsJSON{Enabled: true, LegalNoticeURL: demoLegalNotice, PrivacyPolicyURL: demoPrivacyPolicy, Links: []legalLinkJSON{}}
	}
	links := []legalLinkJSON{}
	// The column is checked JSON written only by patchInstanceSettings.
	_ = json.Unmarshal([]byte(c.LegalExtraLinks), &links)
	return legalSettingsJSON{
		Enabled: c.LegalEnabled == 1, LegalNoticeURL: c.LegalNoticeUrl, PrivacyPolicyURL: c.PrivacyPolicyUrl, Links: links,
	}
}

// legalInfo returns the links to show, or nil when they are off or empty, so
// addresses an administrator switched off never leave the server.
func (s *Server) legalInfo(c store.InstanceSetting) *legalInfoJSON {
	l := s.legalSettings(c)
	if !l.Enabled || (l.LegalNoticeURL == "" && l.PrivacyPolicyURL == "" && len(l.Links) == 0) {
		return nil
	}
	opt := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	return &legalInfoJSON{LegalNoticeURL: opt(l.LegalNoticeURL), PrivacyPolicyURL: opt(l.PrivacyPolicyURL), Links: l.Links}
}

// validate trims the input and checks it; field names are prefixed "legal.".
func (in *legalSettingsJSON) validate(v *apperr.Validation) {
	in.LegalNoticeURL = strings.TrimSpace(in.LegalNoticeURL)
	in.PrivacyPolicyURL = strings.TrimSpace(in.PrivacyPolicyURL)
	v.Check(in.LegalNoticeURL != "" && !legalURL(in.LegalNoticeURL), "legal.legal_notice_url", "validation.url")
	v.Check(in.PrivacyPolicyURL != "" && !legalURL(in.PrivacyPolicyURL), "legal.privacy_policy_url", "validation.url")
	if in.Links == nil {
		in.Links = []legalLinkJSON{}
	}
	v.Check(len(in.Links) > maxLegalExtra, "legal.links", "validation.range")
	for i := range in.Links {
		l := &in.Links[i]
		l.Label = strings.TrimSpace(l.Label)
		l.URL = strings.TrimSpace(l.URL)
		prefix := "legal.links." + strconv.Itoa(i) + "."
		v.Check(l.Label == "", prefix+"label", "validation.required")
		v.Check(utf8.RuneCountInString(l.Label) > maxLegalLabel, prefix+"label", "validation.length")
		v.Check(!legalURL(l.URL), prefix+"url", "validation.url")
	}
}

// legalURL reports whether u is a full http(s) address short enough to store.
func legalURL(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "" && len(u) <= maxLegalURL
}
