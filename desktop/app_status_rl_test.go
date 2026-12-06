package main

import (
	"errors"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/freelane"
)

func TestRateLimitedMeIsSlowNotDown(t *testing.T) {
	var g gwTrack
	now := time.Now()
	rl := &freelane.LimitError{Kind: "rate_limited", RetryAfter: time.Second}
	for i := 0; i < 3; i++ {
		ms, ok := gwOutcome(rl, 40)
		g.record(now, ms, ok)
	}
	if st, _ := g.status(); st.Level != "slow" {
		t.Errorf("429s gave %q, want slow", st.Level)
	}
	// Control: a real failure still counts.
	if _, ok := gwOutcome(errors.New("boom"), 40); ok {
		t.Error("plain error counted as up")
	}
}
