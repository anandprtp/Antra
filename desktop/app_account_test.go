package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/freelane"
)

func TestTooManyDevicesMessage(t *testing.T) {
	m := activateMessage(&freelane.LimitError{Kind: "too_many_devices", RetryAfter: 3 * time.Hour})
	if strings.Contains(m, "website") || !strings.Contains(m, "Sign out on another device") || !strings.Contains(m, "try again in about 3 hours") {
		t.Fatal(m)
	}
}

func TestActivateLimitMessages(t *testing.T) {
	m := activateMessage(&freelane.LimitError{Kind: "account_too_new", RetryAfter: 20 * time.Hour})
	if !strings.Contains(m, "one day after sign-up") || !strings.Contains(m, "try again in about 20 hours") {
		t.Fatal(m)
	}
	m = activateMessage(&freelane.LimitError{Kind: "rate_limited", RetryAfter: 5 * time.Minute})
	if !strings.Contains(m, "Too many sign-ins from this network") || !strings.Contains(m, "try again in a few minutes") {
		t.Fatal(m)
	}
}

func TestLocalURL(t *testing.T) {
	ok := []string{"http://127.0.0.1:8790", "http://localhost:1", "http://127.0.0.1:65535/"}
	bad := []string{"", "https://127.0.0.1:8790", "http://127.0.0.1", "http://evil.com:80", "http://127.0.0.2:80",
		"http://user@127.0.0.1:80", "http://127.0.0.1:80/x", "http://127.0.0.1:80?a=1", "http://localhost.evil.com:80",
		"http://127.0.0.1:0", "http://127.0.0.1:99999", "ftp://localhost:21", "http://[::1]:80"}
	for _, s := range ok {
		if _, _, good := localURL(s); !good {
			t.Errorf("refused %q", s)
		}
	}
	for _, s := range bad {
		if _, _, good := localURL(s); good {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestApplyDevOverridesGateway(t *testing.T) {
	old, oldP := gatewayURL, profile
	t.Cleanup(func() { gatewayURL, profile = old, oldP })
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	applyDevOverrides(env(map[string]string{"ANTRA_FREE_GATEWAY": "https://go.example.com"}))
	if gatewayURL != old {
		t.Fatalf("refused override changed the gateway: %s", gatewayURL)
	}
	applyDevOverrides(env(nil))
	if gatewayURL != old {
		t.Fatalf("unset env changed the gateway: %s", gatewayURL)
	}
	applyDevOverrides(env(map[string]string{"ANTRA_FREE_GATEWAY": "http://localhost:8790/"}))
	if gatewayURL != "http://localhost:8790" {
		t.Fatalf("gateway %s", gatewayURL)
	}
}

// Any accepted dev override moves the device key, tokens, settings and queue to Antra/dev; a refused one does not.
func TestDevOverrideUsesDevProfile(t *testing.T) {
	oldG, oldP := gatewayURL, profile
	t.Cleanup(func() { gatewayURL, profile = oldG, oldP })
	profile = "Antra"
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	applyDevOverrides(env(map[string]string{"ANTRA_FREE_GATEWAY": "https://go.example.com", "ANTRA_FREE_SITE": "http://10.0.0.1:80"}))
	if profile != "Antra" {
		t.Fatalf("refused overrides changed the profile: %s", profile)
	}
	applyDevOverrides(env(map[string]string{"ANTRA_FREE_GATEWAY": "http://127.0.0.1:8790"}))
	if profile != filepath.Join("Antra", "dev") {
		t.Fatalf("gateway override kept profile %s", profile)
	}
	profile = "Antra"
	applyDevOverrides(env(map[string]string{"ANTRA_FREE_SITE": "http://localhost:8790"}))
	if profile != filepath.Join("Antra", "dev") {
		t.Fatalf("site override kept profile %s", profile)
	}
	// the account state really lives there
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewApp().acct()
	if err != nil {
		t.Fatal(err)
	}
	if s.dir != filepath.Join(cfg, "Antra", "dev") {
		t.Fatalf("account dir %s", s.dir)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "device.key")); err != nil {
		t.Fatalf("device key not in the dev profile: %v", err)
	}
}

// ANTRA_LEGACY_DIR (Task 13 built-app pass): the import reads a copy of an old config dir, but only in a dev
// session (a loopback gateway or site override is active, so the profile is Antra/dev) and only for an existing dir.
func TestLegacyDirOverrideDevOnly(t *testing.T) {
	oldG, oldP, oldL := gatewayURL, profile, legacyDir
	t.Cleanup(func() { gatewayURL, profile, legacyDir = oldG, oldP, oldL })
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	dir := t.TempDir()
	want := legacyDir()
	profile = "Antra"
	applyDevOverrides(env(map[string]string{"ANTRA_LEGACY_DIR": dir}))
	if legacyDir() != want {
		t.Fatal("override honoured outside a dev session")
	}
	applyDevOverrides(env(map[string]string{"ANTRA_FREE_GATEWAY": "http://127.0.0.1:8790", "ANTRA_LEGACY_DIR": filepath.Join(dir, "missing")}))
	if legacyDir() != want {
		t.Fatal("a missing dir was accepted")
	}
	applyDevOverrides(env(map[string]string{"ANTRA_FREE_GATEWAY": "http://127.0.0.1:8790", "ANTRA_LEGACY_DIR": dir}))
	if legacyDir() != dir {
		t.Fatalf("dev override not used: %q", legacyDir())
	}
}
