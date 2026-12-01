package config

import (
	"os"
	"testing"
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
		"invalid cidr":    {"TORQ_TRUSTED_PROXIES": "10.0.0.0/8, nope"},
		"relative base":   {"TORQ_BASE_URL": "/torq"},
		"ftp base":        {"TORQ_BASE_URL": "ftp://x"},
		"upload zero":     {"TORQ_MAX_UPLOAD_MB": "0"},
		"upload negative": {"TORQ_MAX_UPLOAD_MB": "-3"},
		"upload non-int":  {"TORQ_MAX_UPLOAD_MB": "lots"},
		"bad cookie":      {"TORQ_COOKIE_SECURE": "maybe"},
		"bad log format":  {"TORQ_LOG_FORMAT": "xml"},
		"bad log level":   {"TORQ_LOG_LEVEL": "loud"},
		"bad demo mode":   {"TORQ_DEMO_MODE": "yes"},
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env(m)); err == nil {
				t.Fatal("expected error")
			}
		})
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
