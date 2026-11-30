package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func oidcEnv(extra map[string]string) map[string]string {
	m := map[string]string{
		"TORQ_BASE_URL": "https://torq.example", "TORQ_OIDC_ISSUER": "https://id.example/application/o/torq/",
		"TORQ_OIDC_CLIENT_ID": "torq", "TORQ_OIDC_CLIENT_SECRET": "s3cret",
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestLoadOIDCOff(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC != nil || cfg.LocalSignInAdminsOnly {
		t.Fatalf("got %+v, local %v", cfg.OIDC, cfg.LocalSignInAdminsOnly)
	}
}

func TestLoadOIDC(t *testing.T) {
	cfg, err := Load(env(oidcEnv(map[string]string{
		"TORQ_OIDC_SCOPES": "groups, offline_access", "TORQ_OIDC_LABEL": "Authentik",
		"TORQ_OIDC_AUTO_CREATE": "true", "TORQ_OIDC_DEFAULT_ROLE": "Viewer",
		"TORQ_OIDC_ROLE_MAPPING": "torq-admins=admin; torq-mechanics = Mechanic\n/club/a=b=c",
		"TORQ_LOCAL_SIGNIN":      "false",
	})))
	if err != nil {
		t.Fatal(err)
	}
	o := cfg.OIDC
	if o == nil || o.ClientSecret != "s3cret" || o.Label != "Authentik" || !o.AutoCreate || o.DefaultRole != "Viewer" ||
		o.GroupsClaim != "groups" || !slices.Equal(o.Scopes, []string{"groups", "offline_access"}) || !cfg.LocalSignInAdminsOnly {
		t.Fatalf("got %+v, local %v", o, cfg.LocalSignInAdminsOnly)
	}
	want := []RoleMap{{"torq-admins", "admin"}, {"torq-mechanics", "Mechanic"}, {"/club/a", "b=c"}}
	if !slices.Equal(o.RoleMapping, want) {
		t.Fatalf("mapping %+v", o.RoleMapping)
	}
}

func TestLoadOIDCDefaults(t *testing.T) {
	cfg, err := Load(env(oidcEnv(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if o := cfg.OIDC; o.AutoCreate || o.DefaultRole != "member" || o.Label != "" || len(o.Scopes) != 0 || cfg.LocalSignInAdminsOnly {
		t.Fatalf("got %+v", o)
	}
}

func TestLoadOIDCSecretFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(env(oidcEnv(map[string]string{"TORQ_OIDC_CLIENT_SECRET": "", "TORQ_OIDC_CLIENT_SECRET_FILE": file})))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.ClientSecret != "from-file" {
		t.Fatalf("secret %q", cfg.OIDC.ClientSecret)
	}
	if _, err := Load(env(oidcEnv(map[string]string{"TORQ_OIDC_CLIENT_SECRET_FILE": file}))); err == nil {
		t.Fatal("both secrets accepted")
	}
}

func TestLoadOIDCLoopbackHTTP(t *testing.T) {
	for _, issuer := range []string{"http://localhost:9000", "http://127.0.0.1:18091"} {
		if _, err := Load(env(oidcEnv(map[string]string{"TORQ_OIDC_ISSUER": issuer}))); err != nil {
			t.Fatalf("%s: %v", issuer, err)
		}
	}
}

func TestLoadOIDCDemo(t *testing.T) {
	cfg, err := Load(env(oidcEnv(map[string]string{"TORQ_DEMO_MODE": "true", "TORQ_LOCAL_SIGNIN": "false"})))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC != nil || cfg.LocalSignInAdminsOnly {
		t.Fatal("demo mode kept single sign-on")
	}
}

func TestLoadOIDCErrors(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"issuer only":       {map[string]string{"TORQ_OIDC_ISSUER": "https://id.example"}, "TORQ_OIDC_CLIENT_ID"},
		"client only":       {map[string]string{"TORQ_OIDC_CLIENT_ID": "torq"}, "TORQ_OIDC_ISSUER"},
		"secret only":       {map[string]string{"TORQ_OIDC_CLIENT_SECRET": "x"}, "TORQ_OIDC_CLIENT_SECRET"},
		"local off alone":   {map[string]string{"TORQ_LOCAL_SIGNIN": "false"}, "TORQ_LOCAL_SIGNIN"},
		"local bad":         {oidcEnv(map[string]string{"TORQ_LOCAL_SIGNIN": "maybe"}), "TORQ_LOCAL_SIGNIN"},
		"http issuer":       {oidcEnv(map[string]string{"TORQ_OIDC_ISSUER": "http://id.example"}), "TORQ_OIDC_ISSUER"},
		"no base url":       {oidcEnv(map[string]string{"TORQ_BASE_URL": ""}), "TORQ_BASE_URL"},
		"auto create bad":   {oidcEnv(map[string]string{"TORQ_OIDC_AUTO_CREATE": "yes"}), "TORQ_OIDC_AUTO_CREATE"},
		"mapping no equals": {oidcEnv(map[string]string{"TORQ_OIDC_ROLE_MAPPING": "admins"}), "TORQ_OIDC_ROLE_MAPPING"},
		"mapping no role":   {oidcEnv(map[string]string{"TORQ_OIDC_ROLE_MAPPING": "admins="}), "TORQ_OIDC_ROLE_MAPPING"},
		"missing file":      {oidcEnv(map[string]string{"TORQ_OIDC_CLIENT_SECRET": "", "TORQ_OIDC_CLIENT_SECRET_FILE": "/nope"}), "TORQ_OIDC_CLIENT_SECRET_FILE"},
		"long label":        {oidcEnv(map[string]string{"TORQ_OIDC_LABEL": strings.Repeat("x", 41)}), "TORQ_OIDC_LABEL"},
		"none no mapping":   {oidcEnv(map[string]string{"TORQ_OIDC_DEFAULT_ROLE": "none"}), "TORQ_OIDC_ROLE_MAPPING"},
	}
	for name, c := range cases {
		_, err := Load(env(c.env))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want mention of %s", name, err, c.want)
		}
	}
}

func TestLoadOIDCGroupsRequired(t *testing.T) {
	cfg, err := Load(env(oidcEnv(map[string]string{"TORQ_OIDC_DEFAULT_ROLE": "None", "TORQ_OIDC_ROLE_MAPPING": "torq=member"})))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OIDC.GroupsRequired() {
		t.Fatal("none not recognized")
	}
	cfg, err = Load(env(oidcEnv(nil)))
	if err != nil || cfg.OIDC.GroupsRequired() {
		t.Fatalf("default member: %v", err)
	}
}
