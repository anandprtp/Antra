package meta

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

func amzFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/amazon/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func amzLoader(t *testing.T) (Amazon, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var uas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		uas = append(uas, r.Header.Get("User-Agent"))
		mu.Unlock()
		switch r.URL.Path {
		case "/albums/B00122DF16":
			w.Write(amzFile(t, "album.html"))
		case "/tracks/B00122D96C":
			w.Write(amzFile(t, "track.html"))
		case "/playlists/PL1":
			w.Write(amzFile(t, "playlist.html"))
		case "/albums/BARE":
			w.Write([]byte("<html><body>nothing here</body></html>"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return Amazon{Base: srv.URL}, &uas
}

func amzLink(kind links.Kind, id string) links.Link {
	return links.Link{Service: links.Amazon, Kind: kind, ID: id, Region: "com"}
}

func TestAmazonJSONLD(t *testing.T) {
	a, uas := amzLoader(t)
	r, err := a.Load(context.Background(), amzLink(links.Album, "B00122DF16"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Reanimation" || r.Artist != "Linkin Park" || r.Date != "2006-08-28" || !strings.HasPrefix(r.ArtURL, "https://") {
		t.Fatalf("head = %+v", r)
	}
	if len(r.Tracks) != 5 || r.Truncated {
		t.Fatalf("tracks = %d truncated=%v", len(r.Tracks), r.Truncated)
	}
	want := []struct {
		title string
		ms    int
	}{{"Opening", 68000}, {"Pts.Of.Athrty (Jay Gordon Reanimation)", 226000}, {"Enth E Nd (Kutmasta Kurt Reanimation) [feat. Motion Man]", 240000}, {"[Chali]", 24000}}
	for i, w := range want {
		tr := r.Tracks[i]
		if tr.Title != w.title || tr.DurationMs != w.ms || tr.TrackNumber != i+1 {
			t.Errorf("track %d = %q %dms #%d, want %q %dms #%d", i, tr.Title, tr.DurationMs, tr.TrackNumber, w.title, w.ms, i+1)
		}
	}
	tr := r.Tracks[0]
	if tr.Artist != "Linkin Park" || tr.Album != "Reanimation" || tr.AlbumArtist != "Linkin Park" || tr.ReleaseDate != "2006-08-28" || tr.Year != 2006 ||
		tr.Source != "amazon" || tr.ISRC != "" || tr.Explicit != nil || tr.ArtURL != r.ArtURL {
		t.Fatalf("track = %+v", tr)
	}
	if r.Tracks[0].AmazonASIN != "B00122D96C" || r.Tracks[1].AmazonASIN != "B00122ERNQ" {
		t.Fatalf("track ASINs = %q %q", r.Tracks[0].AmazonASIN, r.Tracks[1].AmazonASIN)
	}
	if !strings.Contains((*uas)[0], "Googlebot") {
		t.Fatalf("User-Agent = %q: Amazon only serves the JSON-LD page to its crawler", (*uas)[0])
	}
}

func TestAmazonPageWithoutJSONLDIsAnError(t *testing.T) {
	a, _ := amzLoader(t)
	r, err := a.Load(context.Background(), amzLink(links.Album, "BARE"))
	if err == nil || len(r.Tracks) != 0 {
		t.Fatalf("got %+v, %v; want an error and no tracks", r, err)
	}
	if _, err := a.Load(context.Background(), amzLink(links.Album, "MISSING")); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404 err = %v", err)
	}
}

func TestAmazonTrackPage(t *testing.T) {
	a, _ := amzLoader(t)
	r, err := a.Load(context.Background(), amzLink(links.Track, "B00122D96C"))
	if err != nil || len(r.Tracks) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	tr := r.Tracks[0]
	if tr.Title != "Opening" || tr.Artist != "Linkin Park" || tr.Album != "Reanimation" || tr.ISRC != "USWB10201913" ||
		tr.DurationMs != 68000 || tr.ReleaseDate != "2002-07-29" || !strings.HasPrefix(tr.ArtURL, "https://") {
		t.Fatalf("track = %+v", tr)
	}
}

func TestAmazonPlaylistRows(t *testing.T) {
	a, _ := amzLoader(t)
	r, err := a.Load(context.Background(), amzLink(links.Playlist, "PL1"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Road & Rain" || len(r.Tracks) != 2 {
		t.Fatalf("release = %+v", r)
	}
	if r.Tracks[0].AmazonASIN != "B00122D96C" {
		t.Fatalf("row ASIN = %q", r.Tracks[0].AmazonASIN)
	}
	if r.Tracks[0].TrackNumber != 1 || r.Tracks[1].TrackNumber != 2 || r.Tracks[1].DurationMs != 3826000 || r.Tracks[0].Album != "Reanimation" {
		t.Fatalf("tracks = %+v", r.Tracks)
	}
}

func TestISODuration(t *testing.T) {
	for in, want := range map[string]int{"PT3M20S": 200000, "PT1H2M3S": 3723000, "PT24S": 24000, "PT4M": 240000, "PT1.5S": 1500, "": 0, "garbage": 0, "PT": 0} {
		if got := isoDurationMs(in); got != want {
			t.Errorf("isoDurationMs(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestAmazonPageURLUsesTheLinkRegion(t *testing.T) {
	got := Amazon{}.pageURL(links.Link{Kind: links.Album, ID: "B1", Region: "co.uk"})
	if got != "https://music.amazon.co.uk/albums/B1" {
		t.Fatalf("url = %s", got)
	}
	if got := (Amazon{}).pageURL(links.Link{Kind: links.Playlist, ID: "P", Region: ""}); got != "https://music.amazon.com/playlists/P" {
		t.Fatalf("default region url = %s", got)
	}
}

func TestAmazonByArtistArray(t *testing.T) {
	doc := `<script type="application/ld+json">{"@type":"MusicAlbum","name":"A","byArtist":[{"name":"One"},{"name":"Two"}],"track":[{"@type":"MusicRecording","name":"S","duration":"PT1M","position":1}]}</script>`
	r, err := amzAlbum(doc, "")
	if err != nil || r.Artist != "One, Two" || r.Tracks[0].Artist != "One, Two" {
		t.Fatalf("%v %+v", err, r)
	}
}
