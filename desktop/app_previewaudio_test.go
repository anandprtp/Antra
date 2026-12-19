package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLookupPreview(t *testing.T) {
	var itunesCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/track/isrc:GOOD1":
			w.Write([]byte(`{"preview":"https://cdnt-preview.dzcdn.net/a.mp3"}`))
		case strings.HasPrefix(r.URL.Path, "/track/isrc:"):
			w.Write([]byte(`{"preview":""}`))
		case r.URL.Path == "/search":
			itunesCalls.Add(1)
			// a cover act first: must be skipped because the artist does not match
			w.Write([]byte(`{"results":[
				{"trackName":"Mr. Brightside","artistName":"Tribute Band","previewUrl":"https://audio.example/cover.m4a"},
				{"trackName":"Mr. Brightside","artistName":"The Killers","previewUrl":"https://audio.example/real.m4a"}]}`))
		}
	}))
	defer srv.Close()
	oldD, oldI := previewDeezerAPI, previewITunesAPI
	previewDeezerAPI, previewITunesAPI = srv.URL, srv.URL
	defer func() { previewDeezerAPI, previewITunesAPI = oldD, oldI; previewLookups.m = map[string]string{} }()
	previewLookups.m = map[string]string{}
	ctx, c := context.Background(), srv.Client()

	if got := lookupPreview(ctx, c, "GOOD1", "X", "Y"); got != "https://cdnt-preview.dzcdn.net/a.mp3" {
		t.Fatalf("deezer by isrc: %q", got)
	}
	if got := lookupPreview(ctx, c, "EMPTY1", "Mr. Brightside", "The Killers"); got != "https://audio.example/real.m4a" {
		t.Fatalf("itunes fallback must skip the cover act: %q", got)
	}
	if got := lookupPreview(ctx, c, "", "Some Other Song", "Nobody"); got != "" {
		t.Fatalf("no match must be empty: %q", got)
	}
	n := itunesCalls.Load()
	lookupPreview(ctx, c, "", "Some Other Song", "Nobody")
	if itunesCalls.Load() != n {
		t.Fatal("a miss must be cached, not asked again")
	}
}

func TestLooseMatch(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"Don't Stop", "Dont Stop", true}, {"Get Lucky (Radio Edit)", "Get Lucky", true}, {"Mr. Brightside", "Smile Like You Mean It", false}, {"", "x", false}} {
		if looseMatch(c.a, c.b) != c.want {
			t.Errorf("looseMatch(%q,%q) != %v", c.a, c.b, c.want)
		}
	}
}
