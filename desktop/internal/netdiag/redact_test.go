package netdiag

import (
	"strings"
	"testing"
)

func TestRedactProxyForms(t *testing.T) {
	for _, in := range []string{
		"user:pw@host:3128", "http://user:pw@host:3128", "socks5://user:pw@host:1080",
		"http://user:pw@[2001:db8::1]:8080", "user:pw@[::1]:3128",
	} {
		got := redactProxy(in)
		if strings.Contains(got, "pw") || strings.Contains(got, "user") || !strings.Contains(got, "***@") {
			t.Errorf("redactProxy(%q) = %q", in, got)
		}
	}
	if got := redactProxy("http://proxy.corp:8080"); got != "http://proxy.corp:8080" {
		t.Errorf("credential-free proxy altered: %q", got)
	}
}

func TestProbeErrorRedacted(t *testing.T) {
	r := Report{Antra: []Probe{{Host: "x", Stage: "tcp", Error: "dial via user:pw@proxy:3128 failed"}}}
	if strings.Contains(Render(&r), "pw") {
		t.Error("error text leaked scheme-less credentials")
	}
}
