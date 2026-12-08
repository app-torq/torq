package mfa

import (
	"encoding/hex"
	"testing"
)

func TestAndroidOrigin(t *testing.T) {
	b, _ := hex.DecodeString("8C9CA6BE37A3CD1DD656F7AD7929CB60D1B1A29553ED69AD460794B8D651D5C4")
	if got := AndroidOrigin([32]byte(b)); got != "android:apk-key-hash:jJymvjejzR3WVveteSnLYNGxopVT7WmtRgeUuNZR1cQ" {
		t.Fatalf("got %q", got)
	}
}
