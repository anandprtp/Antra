// Package extlink decides which links may be handed to the OS browser.
package extlink

import (
	"net/url"
	"strings"
)

// Safe reports whether raw is a plain https link to a real host: no credentials
// ("https://patreon.com@evil/"), no whitespace or control characters. The OS opener
// resolves file:, smb: and custom protocol handlers, so nothing else may pass.
func Safe(raw string) bool {
	if raw == "" {
		return false
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return u.User == nil && u.Hostname() != ""
}
