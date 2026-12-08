package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/app-torq/torq/internal/config"
)

const defaultAssetLinks = `[{"relation":["delegate_permission/common.handle_all_urls","delegate_permission/common.get_login_creds"],` +
	`"target":{"namespace":"android_app","package_name":"tech.torqapp.mobile","sha256_cert_fingerprints":[` +
	`"8C:9C:A6:BE:37:A3:CD:1D:D6:56:F7:AD:79:29:CB:60:D1:B1:A2:95:53:ED:69:AD:46:07:94:B8:D6:51:D5:C4"`

func getAssetLinks(t *testing.T, e *env) string {
	t.Helper()
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/assetlinks.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=3600" {
		t.Errorf("cache control %q", cc)
	}
	return rec.Body.String()
}

func TestAssetLinks(t *testing.T) {
	// Without TORQ_BASE_URL.
	if got := getAssetLinks(t, newEnv(t)); got != defaultAssetLinks+`]}}]` {
		t.Fatalf("body %s", got)
	}
	// With TORQ_BASE_URL and in the demo.
	cfg, err := config.Load(func(k string) string {
		switch k {
		case "TORQ_DATA_DIR":
			return t.TempDir()
		case "TORQ_BASE_URL":
			return "https://torq.example.org"
		case "TORQ_DEMO_MODE":
			return "true"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := getAssetLinks(t, newEnvWithConfig(t, cfg)); got != defaultAssetLinks+`]}}]` {
		t.Fatalf("demo body %s", got)
	}
}

func TestAssetLinksExtraFingerprint(t *testing.T) {
	e := passkeyEnvWith(t, "ab:cd:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:01")
	want := defaultAssetLinks + `,"AB:CD:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:01"]}}]`
	if got := getAssetLinks(t, e); got != want {
		t.Fatalf("body %s", got)
	}
}
