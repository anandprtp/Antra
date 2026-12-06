package main

import (
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/netdiag"
)

const (
	statusFresh = 30 * time.Second // GatewayStatus reuses an AccountStatus result younger than this
	slowAfterMs = 2000
)

// Status is the gateway dot in the title strip: ok | slow | down | unknown.
type Status struct {
	Level string `json:"level"`
	Ms    int    `json:"ms"`
}

// gwTrack remembers the outcomes of the `/me` call AccountStatus makes (C6-R7: no health route exists).
// It is process-wide because it is fed from AccountStatus and read by GatewayStatus.
type gwTrack struct {
	mu     sync.Mutex
	at     time.Time
	ms     int
	ok     bool
	fails  int  // consecutive failures
	everOK bool // some call worked
}

var gw gwTrack

// gwOutcome turns a /me result into a record. A revoked session or a 429 is the gateway
// answering; a rate-limited answer counts as slow (amber), not as a failure.
func gwOutcome(err error, ms int) (int, bool) {
	var le *freelane.LimitError
	switch {
	case err == nil, errors.Is(err, freelane.ErrSignedOut):
		return ms, true
	case errors.As(err, &le) && le.Kind == "rate_limited":
		return max(ms, slowAfterMs), true
	}
	return ms, false
}

func (g *gwTrack) record(at time.Time, ms int, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.at, g.ms, g.ok = at, ms, ok
	if ok {
		g.fails, g.everOK = 0, true
	} else {
		g.fails++
	}
}

func (g *gwTrack) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.at, g.ms, g.ok, g.fails, g.everOK = time.Time{}, 0, false, 0, false
}

// level: green under 2 s; amber when slower, or the last call failed after an earlier success; red after two failures in a row.
func (g *gwTrack) status() (Status, time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := Status{Level: "unknown", Ms: g.ms}
	switch {
	case g.at.IsZero():
	case g.fails >= 2:
		st.Level = "down"
	case !g.ok:
		if g.everOK {
			st.Level = "slow"
		}
	case g.ms >= slowAfterMs:
		st.Level = "slow"
	default:
		st.Level = "ok"
	}
	return st, g.at
}

// GatewayStatus is the status dot. A recent AccountStatus result is reused; otherwise it asks once.
func (a *App) GatewayStatus() Status {
	if st, at := gw.status(); !at.IsZero() && a.clock().Sub(at) < statusFresh {
		return st
	}
	a.AccountStatus() // records the /me outcome when signed in
	st, _ := gw.status()
	return st
}

// DiagnoseNetwork probes the gateway and the direct sources the app calls, plus two controls.
func (a *App) DiagnoseNetwork() netdiag.Report {
	hosts := []netdiag.Host{{Label: "Antra download service", Host: gatewayHost()}}
	for _, h := range directHosts {
		hosts = append(hosts, h)
	}
	return netdiag.Diagnose(a.context(), hosts)
}

// directHosts are the sources the free app calls itself, without the gateway.
var directHosts = []netdiag.Host{
	{Label: "Deezer", Host: "api.deezer.com"},
	{Label: "YouTube Music", Host: "music.youtube.com"},
	{Label: "JioSaavn", Host: "www.jiosaavn.com"},
	{Label: "NetEase FLAC site", Host: "flac.music.hi.cn"},
	{Label: "Lyrics (LRCLIB)", Host: "lrclib.net"},
}

func gatewayHost() string {
	u, err := url.Parse(gatewayURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
