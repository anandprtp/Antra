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

func TestLookupAlbumPreview(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/lookup" && q.Get("id") == "111":
			// the collection row first, then a song without a preview: both must be skipped
			w.Write([]byte(`{"results":[{"wrapperType":"collection","collectionId":111},{"kind":"song","previewUrl":""},{"kind":"song","previewUrl":"https://audio.example/apple.m4a"}]}`))
		case r.URL.Path == "/lookup" && q.Get("id") == "222":
			w.Write([]byte(`{"results":[{"kind":"song","previewUrl":"https://audio.example/searched.m4a"}]}`))
		case r.URL.Path == "/lookup" && q.Get("id") == "999":
			w.Write([]byte(`{"results":[{"kind":"song","previewUrl":"https://audio.example/WRONG.m4a"}]}`))
		case r.URL.Path == "/search":
			w.Write([]byte(`{"results":[{"collectionId":999,"collectionName":"Hot Fuss","artistName":"Tribute Band"},{"collectionId":222,"collectionName":"Hot Fuss (Deluxe)","artistName":"The Killers"}]}`))
		}
	}))
	defer srv.Close()
	old := previewITunesAPI
	previewITunesAPI = srv.URL
	defer func() { previewITunesAPI = old; previewLookups.m = map[string]string{} }()
	previewLookups.m = map[string]string{}
	ctx, c := context.Background(), srv.Client()

	if got := lookupAlbumPreview(ctx, c, "https://music.apple.com/us/album/hot-fuss/111", "Hot Fuss", "The Killers"); got != "https://audio.example/apple.m4a" {
		t.Fatalf("apple card by collection id: %q", got)
	}
	if got := lookupAlbumPreview(ctx, c, "https://open.spotify.com/album/xyz", "Hot Fuss", "The Killers"); got != "https://audio.example/searched.m4a" {
		t.Fatalf("spotify card must skip the same-named album by another artist: %q", got)
	}
	if got := lookupAlbumPreview(ctx, c, "https://open.spotify.com/album/abc", "Unknown Album", "Nobody"); got != "" {
		t.Fatalf("no verified album must be empty: %q", got)
	}
}
