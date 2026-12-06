package main

import (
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
	old := gatewayURL
	t.Cleanup(func() { gatewayURL = old })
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
