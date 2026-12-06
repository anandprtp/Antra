package extlink

import "testing"

func TestSafe(t *testing.T) {
	ok := []string{"https://www.patreon.com/antra", "HTTPS://example.com/a?b=c#d"}
	bad := []string{"", "http://patreon.com", "file:///etc/passwd", "javascript:alert(1)", "smb://h/s", "ms-msdt:/x",
		"https://patreon.com@evil.example/", "https://u:p@example.com/", "https:///path", "https://exa mple.com",
		"https://example.com/\n", " https://example.com", "https://example.com/\x7f", "//example.com"}
	for _, s := range ok {
		if !Safe(s) {
			t.Errorf("refused %q", s)
		}
	}
	for _, s := range bad {
		if Safe(s) {
			t.Errorf("accepted %q", s)
		}
	}
}
