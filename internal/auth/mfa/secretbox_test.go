package mfa

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBox(t *testing.T) {
	dir := t.TempDir()
	b, err := OpenBox(dir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, KeyFile))
	if err != nil || info.Mode().Perm() != 0o600 || info.Size() != 32 {
		t.Fatalf("key file %v %v", info, err)
	}
	sealed := b.Seal(7, []byte("secret"))
	if bytes.Contains(sealed, []byte("secret")) {
		t.Fatal("plain text in the sealed value")
	}
	// The key survives a restart.
	again, err := OpenBox(dir)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := again.Open(7, sealed); err != nil || string(plain) != "secret" {
		t.Fatalf("open %q %v", plain, err)
	}
	if _, err := again.Open(8, sealed); err == nil {
		t.Fatal("opened another user's secret")
	}
	if err := os.WriteFile(filepath.Join(dir, KeyFile), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBox(dir); err == nil {
		t.Fatal("accepted a short key")
	}
}

func TestBoxPurpose(t *testing.T) {
	b, err := OpenBox(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sealed := b.SealFor("webdav", 7, []byte("hunter2"))
	if bytes.Contains(sealed, []byte("hunter2")) {
		t.Fatal("plain text in the sealed value")
	}
	if plain, err := b.OpenFor("webdav", 7, sealed); err != nil || string(plain) != "hunter2" {
		t.Fatalf("open %q %v", plain, err)
	}
	if _, err := b.Open(7, sealed); err == nil {
		t.Fatal("opened a webdav value as an authenticator secret")
	}
	if _, err := b.OpenFor("webdav", 8, sealed); err == nil {
		t.Fatal("opened another user's value")
	}
	if _, err := b.OpenFor("other", 7, sealed); err == nil {
		t.Fatal("opened a value sealed for another purpose")
	}
	if _, err := b.OpenFor("webdav", 7, b.Seal(7, []byte("totp"))); err == nil {
		t.Fatal("opened an authenticator secret as a webdav value")
	}
	if _, err := b.OpenFor("webdav", 7, []byte("x")); err == nil {
		t.Fatal("opened a short value")
	}
}
