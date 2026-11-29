package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

type legalInfoResp struct {
	Legal *legalInfoJSON `json:"legal"`
}

type legalSettingsResp struct {
	Legal legalSettingsJSON `json:"legal"`
}

func TestLegalLinks(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	adm.call(http.MethodPost, "/users", map[string]string{
		"username": "lena", "display_name": "Lena", "password": testPassword, "role": "member",
	}, http.StatusCreated, nil)
	member := e.login("lena", testPassword)
	public := e.client()

	// Off and empty after install.
	var settings legalSettingsResp
	adm.call(http.MethodGet, "/settings/instance", nil, http.StatusOK, &settings)
	if settings.Legal.Enabled || settings.Legal.LegalNoticeURL != "" || settings.Legal.Links == nil || len(settings.Legal.Links) != 0 {
		t.Fatalf("default %+v", settings.Legal)
	}
	var info legalInfoResp
	public.call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info.Legal != nil {
		t.Fatalf("legal shown while off: %+v", info.Legal)
	}

	legal := map[string]any{
		"enabled": true, "legal_notice_url": "  https://garage.example/impressum ", "privacy_policy_url": "",
		"links": []map[string]string{{"label": " Kontakt ", "url": "https://garage.example/kontakt"}},
	}
	member.errorCode(http.MethodPatch, "/settings/instance", map[string]any{"legal": legal}, http.StatusForbidden)
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"legal": legal}, http.StatusOK, &settings)
	if !settings.Legal.Enabled || settings.Legal.LegalNoticeURL != "https://garage.example/impressum" || settings.Legal.Links[0].Label != "Kontakt" {
		t.Fatalf("saved %+v", settings.Legal)
	}

	// Everyone sees the links; the unset privacy policy is null.
	public.call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info.Legal == nil || info.Legal.LegalNoticeURL == nil || *info.Legal.LegalNoticeURL != "https://garage.example/impressum" ||
		info.Legal.PrivacyPolicyURL != nil || len(info.Legal.Links) != 1 {
		t.Fatalf("public %+v", info.Legal)
	}
	var me struct {
		Instance legalInfoResp `json:"instance"`
	}
	member.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if me.Instance.Legal == nil || len(me.Instance.Legal.Links) != 1 {
		t.Fatalf("me %+v", me.Instance.Legal)
	}

	// Other changes keep the links; turning them off keeps the values but
	// hides them from everyone.
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"weekly_digest_hour": 9}, http.StatusOK, &settings)
	if !settings.Legal.Enabled {
		t.Fatal("legal lost on digest change")
	}
	legal["enabled"] = false
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"legal": legal}, http.StatusOK, &settings)
	if settings.Legal.LegalNoticeURL == "" || len(settings.Legal.Links) != 1 {
		t.Fatalf("values lost when off: %+v", settings.Legal)
	}
	public.call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info.Legal != nil {
		t.Fatalf("legal shown while off: %+v", info.Legal)
	}

	// On but empty shows nothing.
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"legal": map[string]any{"enabled": true}}, http.StatusOK, &settings)
	public.call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info.Legal != nil {
		t.Fatalf("empty legal shown: %+v", info.Legal)
	}
}

func TestLegalLinksValidation(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	var bad struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"legal": map[string]any{
		"enabled": true, "legal_notice_url": "garage.example/impressum", "privacy_policy_url": "javascript:alert(1)",
		"links": []map[string]string{
			{"label": "", "url": "ftp://garage.example"},
			{"label": strings.Repeat("ä", 41), "url": "https://garage.example/" + strings.Repeat("x", 500)},
			{"label": strings.Repeat("ä", 40), "url": "http://garage.example"},
		},
	}}, http.StatusUnprocessableEntity, &bad)
	want := map[string]string{
		"legal.legal_notice_url": "validation.url", "legal.privacy_policy_url": "validation.url",
		"legal.links.0.label": "validation.required", "legal.links.0.url": "validation.url",
		"legal.links.1.label": "validation.length", "legal.links.1.url": "validation.url",
	}
	if len(bad.Error.Fields) != len(want) {
		t.Fatalf("fields %v", bad.Error.Fields)
	}
	for f, code := range want {
		if bad.Error.Fields[f] != code {
			t.Fatalf("field %s: %q, all %v", f, bad.Error.Fields[f], bad.Error.Fields)
		}
	}

	six := make([]map[string]string, 6)
	for i := range six {
		six[i] = map[string]string{"label": "L", "url": "https://garage.example"}
	}
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"legal": map[string]any{"links": six}}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["legal.links"] != "validation.range" {
		t.Fatalf("six links %v", bad.Error.Fields)
	}
}

func TestLegalLinksDemo(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	e.srv.Config.DemoMode = true
	if code := adm.errorCode(http.MethodPatch, "/settings/instance", map[string]any{"legal": map[string]any{"enabled": false}}, http.StatusForbidden); code != legalLocked {
		t.Fatalf("demo patch %s", code)
	}
	var info legalInfoResp
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info.Legal == nil || *info.Legal.LegalNoticeURL != demoLegalNotice || *info.Legal.PrivacyPolicyURL != demoPrivacyPolicy {
		t.Fatalf("demo links %+v", info.Legal)
	}
	var settings legalSettingsResp
	adm.call(http.MethodGet, "/settings/instance", nil, http.StatusOK, &settings)
	if !settings.Legal.Enabled || settings.Legal.LegalNoticeURL != demoLegalNotice {
		t.Fatalf("demo settings %+v", settings.Legal)
	}
}
