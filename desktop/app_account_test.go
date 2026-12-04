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
