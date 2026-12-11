package config

import (
	"bytes"
	"encoding/pem"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != "/data" || cfg.ListenAddr != ":8080" || cfg.MaxUploadMB != 25 ||
		cfg.LogFormat != "json" || cfg.LogLevel != "info" || cfg.CookieSecure != CookieSecureAuto {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.SecureCookies() {
		t.Fatal("auto without https base URL must not be secure")
	}
}

func TestLoadSecureAuto(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TORQ_BASE_URL": "https://torq.example/"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "https://torq.example" || !cfg.SecureCookies() {
		t.Fatalf("got %+v", cfg)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"invalid cidr":     {"TORQ_TRUSTED_PROXIES": "10.0.0.0/8, nope"},
		"relative base":    {"TORQ_BASE_URL": "/torq"},
		"ftp base":         {"TORQ_BASE_URL": "ftp://x"},
		"upload zero":      {"TORQ_MAX_UPLOAD_MB": "0"},
		"upload negative":  {"TORQ_MAX_UPLOAD_MB": "-3"},
		"upload non-int":   {"TORQ_MAX_UPLOAD_MB": "lots"},
		"bad cookie":       {"TORQ_COOKIE_SECURE": "maybe"},
		"bad log format":   {"TORQ_LOG_FORMAT": "xml"},
		"bad log level":    {"TORQ_LOG_LEVEL": "loud"},
		"bad demo mode":    {"TORQ_DEMO_MODE": "yes"},
		"backup interval":  {"TORQ_BACKUP_INTERVAL": "daily"},
		"backup too often": {"TORQ_BACKUP_INTERVAL": "30m"},
		"backup negative":  {"TORQ_BACKUP_INTERVAL": "-24h"},
		"backup keep zero": {"TORQ_BACKUP_KEEP": "0"},
		"backup keep text": {"TORQ_BACKUP_KEEP": "all"},
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env(m)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestLoadBackup(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BackupInterval != 0 || cfg.BackupKeep != 7 {
		t.Fatalf("defaults: interval %v, keep %d", cfg.BackupInterval, cfg.BackupKeep)
	}
	for raw, want := range map[string]time.Duration{"0": 0, "0s": 0, "1h": time.Hour, "24h": 24 * time.Hour, "168h": 168 * time.Hour} {
		cfg, err := Load(env(map[string]string{"TORQ_BACKUP_INTERVAL": raw, "TORQ_BACKUP_KEEP": "14"}))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if cfg.BackupInterval != want || cfg.BackupKeep != 14 {
			t.Fatalf("%s: interval %v, keep %d", raw, cfg.BackupInterval, cfg.BackupKeep)
		}
	}
}

func TestTrustedProxies(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TORQ_TRUSTED_PROXIES": "10.0.0.1/8,192.168.1.0/24"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0].String() != "10.0.0.0/8" {
		t.Fatalf("got %v", cfg.TrustedProxies)
	}
}

func TestLoadDemoModeDisablesUploads(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TORQ_DEMO_MODE": "true", "TORQ_MAX_UPLOAD_MB": "50",
		"TORQ_CATALOG_ONLINE_UPDATES": "true", "GEMINI_API_KEY": "g", "TAVILY_API_KEY": "t"}))
	if err != nil {
		t.Fatal(err)
	}
	// Nothing that reaches other servers on a visitor's behalf either.
	if !cfg.DemoMode || cfg.MaxUploadMB != 0 || cfg.CatalogOnlineUpdates || cfg.GeminiAPIKey != "" || cfg.TavilyAPIKey != "" {
		t.Fatalf("got %+v", cfg)
	}
}

func TestLoadMarkdown(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.Markdown {
		t.Fatalf("off by default: %v %v", cfg.Markdown, err)
	}
	cfg, err = Load(env(map[string]string{"TORQ_MARKDOWN": "TRUE"}))
	if err != nil || !cfg.Markdown {
		t.Fatalf("got %v %v", cfg.Markdown, err)
	}
	if _, err := Load(env(map[string]string{"TORQ_MARKDOWN": "yes"})); err == nil {
		t.Fatal("want error for invalid value")
	}
}

func TestLoadSMTP(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.SMTP != nil {
		t.Fatalf("no SMTP by default: %+v %v", cfg.SMTP, err)
	}
	cfg, err = Load(env(map[string]string{"TORQ_SMTP_HOST": "smtp.example.test", "TORQ_SMTP_FROM": "torq@example.test", "TORQ_SMTP_USERNAME": "u", "TORQ_SMTP_PASSWORD": " secret "}))
	if err != nil {
		t.Fatal(err)
	}
	if s := cfg.SMTP; s.Port != 587 || s.Security != "starttls" || s.Password != " secret " || s.Username != "u" {
		t.Fatalf("got %+v", s)
	}
	cfg, err = Load(env(map[string]string{"TORQ_SMTP_HOST": "smtp.example.test", "TORQ_SMTP_FROM": "torq@example.test", "TORQ_SMTP_SECURITY": "TLS"}))
	if err != nil || cfg.SMTP.Port != 465 {
		t.Fatalf("tls default port: %+v %v", cfg.SMTP, err)
	}
	file := t.TempDir() + "/pw"
	if err := os.WriteFile(file, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(env(map[string]string{"TORQ_SMTP_HOST": "h.example.test", "TORQ_SMTP_FROM": "t@example.test", "TORQ_SMTP_USERNAME": "u", "TORQ_SMTP_PASSWORD_FILE": file}))
	if err != nil || cfg.SMTP.Password != "from-file" {
		t.Fatalf("password file: %+v %v", cfg.SMTP, err)
	}
	for name, e := range map[string]map[string]string{
		"bad port":      {"TORQ_SMTP_HOST": "h.example.test", "TORQ_SMTP_FROM": "t@example.test", "TORQ_SMTP_PORT": "x"},
		"port range":    {"TORQ_SMTP_HOST": "h.example.test", "TORQ_SMTP_FROM": "t@example.test", "TORQ_SMTP_PORT": "70000"},
		"bad security":  {"TORQ_SMTP_HOST": "h.example.test", "TORQ_SMTP_FROM": "t@example.test", "TORQ_SMTP_SECURITY": "ssl"},
		"no from":       {"TORQ_SMTP_HOST": "h.example.test"},
		"login in none": {"TORQ_SMTP_HOST": "h.example.test", "TORQ_SMTP_FROM": "t@example.test", "TORQ_SMTP_SECURITY": "none", "TORQ_SMTP_USERNAME": "u"},
		"both secrets":  {"TORQ_SMTP_HOST": "h.example.test", "TORQ_SMTP_FROM": "t@example.test", "TORQ_SMTP_PASSWORD": "a", "TORQ_SMTP_PASSWORD_FILE": file},
	} {
		if _, err := Load(env(e)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestAndroidAPKFingerprints(t *testing.T) {
	const def = "8C:9C:A6:BE:37:A3:CD:1D:D6:56:F7:AD:79:29:CB:60:D1:B1:A2:95:53:ED:69:AD:46:07:94:B8:D6:51:D5:C4"
	extra := [32]byte{0: 0xAB, 31: 0x01}
	load := func(v string) ([][32]byte, error) {
		cfg, err := Load(env(map[string]string{"TORQ_ANDROID_APK_FINGERPRINTS": v}))
		return cfg.AndroidAPKFingerprints, err
	}
	got, err := load("")
	if err != nil || len(got) != 1 || got[0] != releaseAPKFingerprint {
		t.Fatalf("unset: %x %v", got, err)
	}
	for _, v := range []string{
		"AB:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:01",
		"ab00000000000000000000000000000000000000000000000000000000000001",
		" , ab:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:01 ,",
		def + ",ab00000000000000000000000000000000000000000000000000000000000001," + strings.ToLower(def),
		"AB00000000000000000000000000000000000000000000000000000000000001,ab00000000000000000000000000000000000000000000000000000000000001",
	} {
		got, err := load(v)
		if err != nil || len(got) != 2 || got[0] != releaseAPKFingerprint || got[1] != extra {
			t.Errorf("%q: %x %v", v, got, err)
		}
	}
	for _, v := range []string{
		"ab000000000000000000000000000000000000000000000000000000000000", // 31 bytes
		"zz00000000000000000000000000000000000000000000000000000000000001",
		def + ",nope",
	} {
		if _, err := load(v); err == nil || !strings.Contains(err.Error(), "TORQ_ANDROID_APK_FINGERPRINTS") {
			t.Errorf("%q: %v", v, err)
		}
	}
}

func TestLoadLibrary(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LibraryMaxUploadMB != 200 || cfg.OCR || cfg.OCRLanguages != "eng+deu" ||
		cfg.WebDAVEnabled || cfg.WebDAVEndpoint != "" || cfg.WebDAVLabel != "Nextcloud / WebDAV" {
		t.Fatalf("defaults: %+v", cfg)
	}
	cfg, err = Load(env(map[string]string{"TORQ_LIBRARY_MAX_UPLOAD_MB": "2048", "TORQ_OCR": "true",
		"TORQ_OCR_LANGUAGES": "eng+chi_sim", "TORQ_WEBDAV_INTEGRATION": "true",
		"TORQ_WEBDAV_ENDPOINT": "https://cloud.example.test/remote.php/dav/files/{user}/", "TORQ_WEBDAV_LABEL": "Cloud"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LibraryMaxUploadMB != 2048 || !cfg.OCR || cfg.OCRLanguages != "eng+chi_sim" || !cfg.WebDAVEnabled ||
		cfg.WebDAVEndpoint != "https://cloud.example.test/remote.php/dav/files/{user}/" || cfg.WebDAVLabel != "Cloud" {
		t.Fatalf("got %+v", cfg)
	}
	// An endpoint without the switch stays off.
	cfg, err = Load(env(map[string]string{"TORQ_WEBDAV_ENDPOINT": "https://dav.example.test/"}))
	if err != nil || cfg.WebDAVEnabled || cfg.WebDAVEndpoint != "" {
		t.Fatalf("endpoint only: %+v %v", cfg, err)
	}
	// The demo reaches no other servers on a visitor's behalf.
	cfg, err = Load(env(map[string]string{"TORQ_DEMO_MODE": "true", "TORQ_WEBDAV_INTEGRATION": "true", "TORQ_WEBDAV_ENDPOINT": "https://dav.example.test/"}))
	if err != nil || cfg.WebDAVEnabled {
		t.Fatalf("demo: %+v %v", cfg, err)
	}
	for name, e := range map[string]map[string]string{
		"upload zero":       {"TORQ_LIBRARY_MAX_UPLOAD_MB": "0"},
		"upload too large":  {"TORQ_LIBRARY_MAX_UPLOAD_MB": "2049"},
		"upload text":       {"TORQ_LIBRARY_MAX_UPLOAD_MB": "big"},
		"bad ocr":           {"TORQ_OCR": "yes"},
		"bad languages":     {"TORQ_OCR_LANGUAGES": "eng deu"},
		"languages case":    {"TORQ_OCR_LANGUAGES": "ENG"},
		"trailing plus":     {"TORQ_OCR_LANGUAGES": "eng+"},
		"bad webdav switch": {"TORQ_WEBDAV_INTEGRATION": "on"},
		"no endpoint":       {"TORQ_WEBDAV_INTEGRATION": "true"},
		"relative endpoint": {"TORQ_WEBDAV_INTEGRATION": "true", "TORQ_WEBDAV_ENDPOINT": "/dav/{user}"},
		"ftp endpoint":      {"TORQ_WEBDAV_INTEGRATION": "true", "TORQ_WEBDAV_ENDPOINT": "ftp://dav.example.test/"},
	} {
		if _, err := Load(env(e)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestLoadWebDAVCAFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "ca.pem")
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	srv.Close()
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(good, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.pem")
	if err := os.WriteFile(bad, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := map[string]string{"TORQ_WEBDAV_INTEGRATION": "true", "TORQ_WEBDAV_ENDPOINT": "https://localhost:9200/remote.php/webdav/"}
	with := func(path string) map[string]string {
		m := maps.Clone(base)
		m["TORQ_WEBDAV_CA_FILE"] = path
		return m
	}
	cfg, err := Load(env(with(good)))
	if err != nil || !bytes.Equal(cfg.WebDAVCAs, pemBytes) {
		t.Fatalf("good file: err %v, %d bytes", err, len(cfg.WebDAVCAs))
	}
	for _, p := range []string{bad, filepath.Join(dir, "missing.pem")} {
		if _, err := Load(env(with(p))); err == nil {
			t.Errorf("%s: want an error", p)
		}
	}
	cfg, err = Load(env(base))
	if err != nil || cfg.WebDAVCAs != nil {
		t.Fatalf("no file: err %v, CAs %v", err, cfg.WebDAVCAs)
	}
}
