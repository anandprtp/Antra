package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

func TestGatewayLevels(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		do   func(g *gwTrack)
		want string
	}{
		{"nothing yet", func(g *gwTrack) {}, "unknown"},
		{"fast", func(g *gwTrack) { g.record(now, 300, true) }, "ok"},
		{"just under 2 s", func(g *gwTrack) { g.record(now, 1999, true) }, "ok"},
		{"slow", func(g *gwTrack) { g.record(now, 2500, true) }, "slow"},
		{"one failure after a success", func(g *gwTrack) { g.record(now, 300, true); g.record(now, 50, false) }, "slow"},
		{"one failure, never worked", func(g *gwTrack) { g.record(now, 50, false) }, "unknown"},
		{"two failures in a row", func(g *gwTrack) { g.record(now, 300, true); g.record(now, 5, false); g.record(now, 5, false) }, "down"},
		{"failures then recovery", func(g *gwTrack) { g.record(now, 5, false); g.record(now, 5, false); g.record(now, 200, true) }, "ok"},
		{"failure, success, failure is not down", func(g *gwTrack) {
			g.record(now, 5, false)
			g.record(now, 200, true)
			g.record(now, 5, false)
		}, "slow"},
	}
	for _, c := range cases {
		var g gwTrack
		c.do(&g)
		if st, _ := g.status(); st.Level != c.want {
			t.Errorf("%s: level = %q, want %q", c.name, st.Level, c.want)
		}
	}
}

func TestGatewayStatusReusesFreshResult(t *testing.T) {
	gw.reset()
	defer gw.reset()
	base := time.Now()
	a := &App{now: func() time.Time { return base.Add(10 * time.Second) }}
	gw.record(base, 700, true)
	// Fresh (10 s old): answered from the record. Were it to ask, acct() would touch the real config dir and fail the record.
	if st := a.GatewayStatus(); st.Level != "ok" || st.Ms != 700 {
		t.Fatalf("fresh result not reused: %+v", st)
	}
}

func TestGatewayStatusAsksAgainWhenStale(t *testing.T) {
	gw.reset()
	defer gw.reset()
	fk := freelanetest.New(t)
	st, err := newAccountState(fk.URL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.lane.Activate(context.Background(), freelanetest.GoodAT, "pc"); err != nil {
		t.Fatal(err)
	}
	base := time.Now()
	a := &App{now: func() time.Time { return base.Add(time.Minute) }, acc: st}
	gw.record(base, 5000, true) // 60 s old and slow
	if got := a.GatewayStatus(); got.Level != "ok" {
		t.Fatalf("stale record was reused instead of asked again: %+v", got)
	}
}

func TestDiagnoseHostsCoverEverySource(t *testing.T) {
	if gatewayHost() != "go.anandserver.cfd" {
		t.Fatalf("gateway host = %q", gatewayHost())
	}
	want := map[string]bool{"api.deezer.com": false, "music.youtube.com": false, "www.jiosaavn.com": false, "flac.music.hi.cn": false, "lrclib.net": false}
	for _, h := range directHosts {
		want[h.Host] = true
	}
	for h, ok := range want {
		if !ok {
			t.Errorf("host %s is not probed", h)
		}
	}
}

// The preview must equal what the library places for the same tracks, asked of the real code.
func TestNamingPreviewMatchesLibrary(t *testing.T) {
	for _, p := range []naming.Prefs{naming.Defaults(), customPrefs()} {
		got := (&App{}).NamingPreview(p)
		root := t.TempDir()
		lib, err := library.Open(library.Options{Root: root, Naming: p, PlaylistMode: "playlist_folder"})
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, tr := range previewTracks() {
			path, _, _, err := lib.Target(tr, naming.Output{Ext: ".flac", Bits: 16, Rate: 44100})
			if err != nil {
				t.Fatal(err)
			}
			rel, _ := filepath.Rel(root, path)
			want = append(want, filepath.ToSlash(rel))
		}
		if strings.Join(got, "|") != strings.Join(want, "|") || len(got) != 3 {
			t.Errorf("preview %v != library %v", got, want)
		}
	}
}

func customPrefs() naming.Prefs {
	p := naming.Defaults()
	p.FolderStructureTemplate = "{artist}/{album}/"
	p.AlbumTrackFilenameTemplate = "{disc}-{track} {title}"
	p.MultiDiscHandling = "folder"
	return p
}

func TestNamingPreviewDefaultsAndNormalizing(t *testing.T) {
	got := (&App{}).NamingPreview(naming.Defaults())
	if len(got) != 3 || !strings.HasSuffix(got[0], ".flac") || !strings.HasPrefix(got[0], "The Weeknd/2020 - After Hours/") {
		t.Fatalf("default preview = %v", got)
	}
	if !strings.HasPrefix(got[2], "Road Trip/") {
		t.Errorf("playlist track not in its playlist folder: %v", got[2])
	}
	// Invalid prefs come back normalized, never an error or an empty list.
	bad := naming.Prefs{MultiDiscHandling: "nonsense", TrackNumberPadding: 99, TitleCasing: "???"}
	if n := len((&App{}).NamingPreview(bad)); n != 3 {
		t.Errorf("invalid prefs gave %d paths", n)
	}
	// Different prefs give different paths (the preview follows the prefs).
	if strings.Join((&App{}).NamingPreview(customPrefs()), "|") == strings.Join(got, "|") {
		t.Error("preview ignores prefs")
	}
}
