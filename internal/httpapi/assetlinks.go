package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// androidPackage is the torq Android app's package name.
const androidPackage = "tech.torqapp.mobile"

// assetLinks serves the Digital Asset Links statement that lets the Android
// app builds signed with fps use this server's passkeys. The body is built
// once; it is public and needs neither TORQ_BASE_URL nor an exemption in the
// demo.
func assetLinks(fps [][32]byte) http.HandlerFunc {
	type target struct {
		Namespace    string   `json:"namespace"`
		PackageName  string   `json:"package_name"`
		Fingerprints []string `json:"sha256_cert_fingerprints"`
	}
	type statement struct {
		Relation []string `json:"relation"`
		Target   target   `json:"target"`
	}
	t := target{Namespace: "android_app", PackageName: androidPackage, Fingerprints: []string{}}
	for _, fp := range fps {
		parts := make([]string, len(fp))
		for i, b := range fp {
			parts[i] = fmt.Sprintf("%02X", b)
		}
		t.Fingerprints = append(t.Fingerprints, strings.Join(parts, ":"))
	}
	body, err := json.Marshal([]statement{{
		Relation: []string{"delegate_permission/common.handle_all_urls", "delegate_permission/common.get_login_creds"},
		Target:   t,
	}})
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(body)
	}
}
