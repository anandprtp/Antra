package meta

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeDeezerFacts answers /track/isrc:<ISRC> and /album/<id>; album 7 is "After Hours",
// album 8 a compilation.
func fakeDeezerFacts(t *testing.T, albums *int32) Deezer {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/track/isrc:USUG11904206":
			w.Write([]byte(`{"id":1,"title":"Blinding Lights","isrc":"USUG11904206","track_position":9,"disk_number":1,"album":{"id":7,"title":"After Hours"}}`))
		case r.URL.Path == "/track/isrc:GBAAA0000001":
			w.Write([]byte(`{"id":2,"title":"Song","isrc":"GBAAA0000001","track_position":3,"disk_number":2,"album":{"id":8,"title":"Now 99"}}`))
		case strings.HasPrefix(r.URL.Path, "/album/"):
			atomic.AddInt32(albums, 1)
			if r.URL.Path == "/album/7" {
				w.Write([]byte(`{"title":"After Hours (Deluxe)","nb_tracks":14,"upc":"00602508903334","label":"Republic Records","genres":{"data":[{"name":"Pop"},{"name":"R&B"}]}}`))
			} else {
				w.Write([]byte(`{"title":"Now 99","nb_tracks":44,"upc":"999","label":"Compilation Label","genres":{"data":[{"name":"Pop"}]}}`))
			}
		default:
			w.Write([]byte(`{"error":{"type":"DataException","message":"no data","code":800}}`))
		}
	}))
	t.Cleanup(srv.Close)
	return Deezer{Base: srv.URL, HTTP: srv.Client()}
}

func TestFillAlbumFacts(t *testing.T) {
	albumFactsCache.Range(func(k, _ any) bool { albumFactsCache.Delete(k); return true })
	var albums int32
	d := fakeDeezerFacts(t, &albums)
	ctx := context.Background()

	// A Spotify single-track load: no genre, label, UPC, totals or disc.
	tr := Track{Title: "Blinding Lights", Album: "After Hours", ISRC: "USUG11904206", TrackNumber: 9}
	if !d.FillAlbumFacts(ctx, &tr) {
		t.Fatal("nothing filled")
	}
	if strings.Join(tr.Genres, ",") != "Pop,R&B" || tr.Label != "Republic Records" || tr.UPC != "00602508903334" ||
		tr.TrackTotal != 14 || tr.DiscNumber != 1 || tr.TrackNumber != 9 {
		t.Errorf("filled %+v", tr)
	}

	// Values the loader gave are kept; the album is read once per id.
	tr2 := Track{Album: "After Hours", ISRC: "USUG11904206", Label: "Own Label", Genres: []string{"Synthpop"}}
	d.FillAlbumFacts(ctx, &tr2)
	if tr2.Label != "Own Label" || tr2.Genres[0] != "Synthpop" || tr2.TrackTotal != 14 {
		t.Errorf("kept %+v", tr2)
	}
	if albums != 1 {
		t.Errorf("album read %d times, want 1 (cached)", albums)
	}

	// Deezer only knows the song from a compilation: genre yes, the compilation's label and counts no.
	tr3 := Track{Album: "Original Album", ISRC: "GBAAA0000001"}
	d.FillAlbumFacts(ctx, &tr3)
	if len(tr3.Genres) != 1 || tr3.Label != "" || tr3.UPC != "" || tr3.TrackTotal != 0 || tr3.DiscNumber != 0 {
		t.Errorf("compilation facts leaked: %+v", tr3)
	}

	// A guessed ISRC and an unknown one change nothing.
	for _, x := range []Track{{Album: "After Hours", ISRC: "USUG11904206", ISRCGuessed: true}, {ISRC: "XX0000000000"}, {}} {
		if d.FillAlbumFacts(ctx, &x) || x.Label != "" || len(x.Genres) != 0 {
			t.Errorf("changed %+v", x)
		}
	}
}

func TestFillFromITunes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results":[
 {"artistName":"The Weeknd","trackName":"Blinding Lights","collectionName":"Blinding Lights (Remix) - Single","primaryGenreName":"Dance","trackCount":1,"discNumber":1,"trackNumber":1,"trackTimeMillis":216123},
 {"artistName":"The Weeknd","trackName":"Blinding Lights","collectionName":"After Hours (Deluxe)","primaryGenreName":"R&B/Soul","trackCount":17,"discNumber":1,"trackNumber":9,"trackTimeMillis":200046},
 {"artistName":"The Weeknd","trackName":"Blinding Lights","collectionName":"After Hours","primaryGenreName":"R&B/Soul","trackCount":14,"discNumber":1,"trackNumber":9,"trackTimeMillis":200046}]}`))
	}))
	defer srv.Close()
	old := itunesSearchBase
	itunesSearchBase = srv.URL
	defer func() { itunesSearchBase = old }()

	tr := Track{Title: "Blinding Lights", Artist: "The Weeknd", Album: "After Hours", DurationMs: 200040}
	if !FillFromITunes(context.Background(), srv.Client(), &tr) {
		t.Fatal("nothing filled")
	}
	// the 3:36 remix is too long to be this recording; the deluxe edition is not this album
	if tr.Genres[0] != "R&B/Soul" || tr.TrackTotal != 14 || tr.DiscNumber != 1 || tr.TrackNumber != 9 {
		t.Errorf("filled %+v", tr)
	}
	other := Track{Title: "Blinding Lights", Artist: "Someone Else", Album: "After Hours"}
	if FillFromITunes(context.Background(), srv.Client(), &other) {
		t.Errorf("another artist's song was used: %+v", other)
	}
}
