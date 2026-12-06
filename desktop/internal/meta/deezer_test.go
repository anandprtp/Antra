package meta

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

func serve(t *testing.T, status int, body string) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	old := deezerBase
	deezerBase = s.URL
	t.Cleanup(func() { s.Close(); deezerBase = old })
}

func TestParseDeezerTrackLink(t *testing.T) {
	good := map[string]string{
		"https://www.deezer.com/track/3135556":    "3135556",
		"https://deezer.com/en/track/3135556?x=1": "3135556",
		"http://deezer.com/track/1":               "1",
	}
	for in, want := range good {
		if got, ok := ParseDeezerTrackLink(in); !ok || got != want {
			t.Errorf("%q: got %q %v", in, got, ok)
		}
	}
	for _, in := range []string{
		"https://deezer.com/album/1", "https://evil.com/deezer.com/track/1",
		"https://deezer.com.evil.com/track/1", "https://deezer.com/track/abc", "",
	} {
		if _, ok := ParseDeezerTrackLink(in); ok {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestFetchDeezerTrackFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/deezer_track.json")
	if err != nil {
		t.Fatal(err)
	}
	serve(t, 200, string(b))
	got, err := FetchDeezerTrack(context.Background(), "3135556")
	if err != nil {
		t.Fatal(err)
	}
	no := false
	want := Track{
		Title: "Harder, Better, Faster, Stronger", Artist: "Daft Punk",
		Artists: []string{"Daft Punk"}, Album: "Discovery", AlbumArtist: "Daft Punk",
		ISRC: "GBDUW0000059", ReleaseDate: "2001-03-07", Year: 2001,
		TrackNumber: 4, DiscNumber: 1, DurationMs: 226000, DeezerID: "3135556", Explicit: &no,
		ArtURL: "https://cdn-images.dzcdn.net/images/cover/5718f7c81c27e0b2417e2a4c45224f8a/1000x1000-000000-80-0-0.jpg", ArtistImageURL: "https://cdn-images.dzcdn.net/images/artist/638e69b9caaf9f9f3f8826febea7b543/1000x1000-000000-80-0-0.jpg",
		Source: "deezer", Kind: "track", AlbumID: "302127",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestFetchDeezerTrackErrors(t *testing.T) {
	serve(t, 200, `{"error":{"type":"DataException","message":"no data","code":800}}`)
	if _, err := FetchDeezerTrack(context.Background(), "1"); err == nil {
		t.Error("error body accepted")
	}
	serve(t, 500, `oops`)
	if _, err := FetchDeezerTrack(context.Background(), "1"); err == nil {
		t.Error("500 accepted")
	}
}

func TestBadISRCCleared(t *testing.T) {
	serve(t, 200, `{"id":1,"title":"x","isrc":"NOT-AN-ISRC","artist":{"name":"a"}}`)
	got, err := FetchDeezerTrack(context.Background(), "1")
	if err != nil || got.ISRC != "" {
		t.Errorf("got %q %v", got.ISRC, err)
	}
}

func TestExplicitFlag(t *testing.T) {
	serve(t, 200, `{"id":1,"title":"x","explicit_lyrics":true,"artist":{"name":"a"}}`)
	got, _ := FetchDeezerTrack(context.Background(), "1")
	if got.Explicit == nil || !*got.Explicit {
		t.Errorf("true: %v", got.Explicit)
	}
	serve(t, 200, `{"id":1,"title":"x","artist":{"name":"a"}}`)
	got, _ = FetchDeezerTrack(context.Background(), "1")
	if got.Explicit != nil {
		t.Errorf("missing field gave %v", *got.Explicit)
	}
}
