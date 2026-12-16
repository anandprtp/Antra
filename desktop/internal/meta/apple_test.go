package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

func apRead(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/apple/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func apMap(t *testing.T, name string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(apRead(t, name), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// apHead is the real album answer (first page, 3 tracks, next link) with its
// tracks relationship replaced by data and next.
func apHead(t *testing.T, data []any, next string) map[string]any {
	m := apMap(t, "album_p1.json")
	al := m["data"].([]any)[0].(map[string]any)
	tr := al["relationships"].(map[string]any)["tracks"].(map[string]any)
	tr["data"] = data
	if next == "" {
		delete(tr, "next")
	} else {
		tr["next"] = next
	}
	return al
}

func apSong(t *testing.T, n int) map[string]any {
	m := apMap(t, "song_item.json")
	m["id"] = strconv.Itoa(1000 + n)
	at := m["attributes"].(map[string]any)
	at["name"] = fmt.Sprintf("Song %d", n)
	at["trackNumber"] = n
	return m
}

func apSongs(t *testing.T, from, to int) []any {
	var out []any
	for i := from; i <= to; i++ {
		out = append(out, apSong(t, i))
	}
	return out
}

// apFake serves the web player page + bundle, the catalogue API and iTunes.
type apFake struct {
	t       *testing.T
	srv     *httptest.Server
	handler func(w http.ResponseWriter, r *http.Request) bool // true = handled
	tokens  atomic.Int32
	mu      sync.Mutex
	paths   []string
	auths   []string
}

func newApFake(t *testing.T) *apFake {
	f := &apFake{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/us/browse":
			f.tokens.Add(1)
			w.Write(apRead(t, "browse.html"))
		case strings.HasPrefix(r.URL.Path, "/assets/"):
			w.Write(apRead(t, "index.js"))
		default:
			f.mu.Lock()
			f.paths = append(f.paths, r.URL.RequestURI())
			f.auths = append(f.auths, r.Header.Get("Authorization"))
			f.mu.Unlock()
			if f.handler != nil && f.handler(w, r) {
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *apFake) apple() *Apple { return &Apple{Web: f.srv.URL, AMPBase: f.srv.URL, ITunes: f.srv.URL} }

func apLink(kind links.Kind, id, region string) links.Link {
	return links.Link{Service: links.Apple, Kind: kind, ID: id, Region: region}
}

func TestAppleDevToken(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		writeJSON(w, map[string]any{"data": []any{apSong(t, 1)}})
		return true
	}
	a := f.apple()
	for i := 0; i < 3; i++ {
		if _, err := a.Load(context.Background(), apLink(links.Track, "1001", "us")); err != nil {
			t.Fatal(err)
		}
	}
	if f.tokens.Load() != 1 {
		t.Fatalf("token scraped %d times, want once (cached)", f.tokens.Load())
	}
	want := "Bearer eyJhbGciOiJFUzI1NiJ9.eyJpc3MiOiJ0ZXN0IiwiZXhwIjo0MTAyNDQ0ODAwfQ.c2ln"
	for _, au := range f.auths {
		if au != want {
			t.Fatalf("Authorization = %q", au)
		}
	}
}

func TestAppleAlbumFollowsNext(t *testing.T) {
	f := newApFake(t)
	const total, per = 250, 100
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		off := 0
		if r.URL.Path == "/v1/catalog/us/albums/1499378108" {
			writeJSON(w, map[string]any{"data": []any{apHead(t, apSongs(t, 1, per), "/v1/catalog/us/albums/1499378108/tracks?offset=100")}})
			return true
		}
		if r.URL.Path == "/v1/catalog/us/albums/1499378108/tracks" {
			off, _ = strconv.Atoi(r.URL.Query().Get("offset"))
			end := min(off+per, total)
			pg := map[string]any{"data": apSongs(t, off+1, end)}
			if end < total {
				pg["next"] = fmt.Sprintf("/v1/catalog/us/albums/1499378108/tracks?offset=%d", end)
			}
			writeJSON(w, pg)
			return true
		}
		return false
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "1499378108", "us"))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != total || r.Truncated {
		t.Fatalf("got %d tracks, truncated=%v", len(r.Tracks), r.Truncated)
	}
	for i, tr := range r.Tracks {
		if tr.Title != fmt.Sprintf("Song %d", i+1) {
			t.Fatalf("track %d is %q (order or duplicate)", i, tr.Title)
		}
	}
	if r.Title != "After Hours" || r.Tracks[0].Album != "After Hours" || r.Tracks[0].AlbumArtist != "The Weeknd" || r.Tracks[0].ISRC != "USUG12000650" ||
		r.Tracks[0].ArtURL == "" || strings.Contains(r.Tracks[0].ArtURL, "{") {
		t.Fatalf("album fields: %+v", r.Tracks[0])
	}
}

func TestAppleAlbumPartialPageFallsBackToLookup(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/albums/1499378108":
			writeJSON(w, map[string]any{"data": []any{apHead(t, apSongs(t, 1, 100), "/v1/catalog/us/albums/1499378108/tracks?offset=100")}})
		case "/v1/catalog/us/albums/1499378108/tracks":
			w.WriteHeader(500)
		case "/lookup":
			w.Write(apRead(t, "itunes_album.json"))
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "1499378108", "us"))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 3 || r.Tracks[0].Album != "After Hours" || r.Tracks[0].AlbumArtist != "The Weeknd" {
		t.Fatalf("want the 2-track lookup answer, not the 100-track partial: %d %+v", len(r.Tracks), r.Tracks)
	}
	if r.Tracks[1].Explicit == nil || !*r.Tracks[1].Explicit {
		t.Fatal("iTunes explicitness not read")
	}
}

func TestAppleAlbumRepeatedPageIsNotAWalk(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/albums/1499378108":
			writeJSON(w, map[string]any{"data": []any{apHead(t, apSongs(t, 1, 3), "/v1/catalog/us/albums/1499378108/tracks?offset=3")}})
		case "/v1/catalog/us/albums/1499378108/tracks": // ignores offset, same page forever
			writeJSON(w, map[string]any{"data": apSongs(t, 1, 3), "next": "/v1/catalog/us/albums/1499378108/tracks?offset=3"})
		case "/lookup":
			w.Write(apRead(t, "itunes_album.json"))
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "1499378108", "us"))
	if err != nil || len(r.Tracks) != 3 {
		t.Fatalf("err=%v tracks=%d, want the lookup answer", err, len(r.Tracks))
	}
	if n := len(f.paths); n > 6 {
		t.Fatalf("%d requests: the walk did not stop", n)
	}
}

func TestAppleSongLink(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v1/catalog/gb/songs/1001" {
			w.Write(apRead(t, "song.json"))
			return true
		}
		return false
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Track, "1001", "gb"))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 1 {
		t.Fatalf("tracks = %d", len(r.Tracks))
	}
	tr := r.Tracks[0]
	if tr.ISRC != "USUG12000650" || tr.Explicit == nil || !*tr.Explicit || tr.Year != 2020 ||
		tr.PreviewURL == "" || tr.Source != "apple" || tr.DurationMs != 250057 || tr.Title != "Alone Again" ||
		tr.Artist != "The Weeknd" || len(tr.Artists) != 1 {
		t.Fatalf("%+v", tr)
	}
	// a clean song, and one with no rating
	for rating, want := range map[string]string{"clean": "false", "": "nil"} {
		m := apSong(t, 2)
		at := m["attributes"].(map[string]any)
		if rating == "" {
			delete(at, "contentRating")
		} else {
			at["contentRating"] = rating
		}
		it, _ := json.Marshal(m)
		var ai apItem
		json.Unmarshal(it, &ai)
		got, _ := ai.track()
		g := "nil"
		if got.Explicit != nil {
			g = strconv.FormatBool(*got.Explicit)
		}
		if g != want {
			t.Fatalf("rating %q -> %s, want %s", rating, g, want)
		}
	}
}

func TestAppleStorefrontFallback(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v1/catalog/jp/songs/1001" {
			writeJSON(w, map[string]any{"data": []any{apSong(t, 1)}})
			return true
		}
		return false // 404 everywhere else
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Track, "1001", "de"))
	if err != nil || len(r.Tracks) != 1 {
		t.Fatalf("err=%v", err)
	}
	var tried []string
	for _, p := range f.paths {
		tried = append(tried, strings.Split(p, "/")[3])
	}
	want := []string{"de", "cn", "tw", "hk", "jp"}
	if strings.Join(tried, ",") != strings.Join(want, ",") {
		t.Fatalf("storefronts tried %v, want %v", tried, want)
	}
}

func TestAppleSongFallsBackToLookup(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/lookup" {
			w.Write(apRead(t, "itunes_album.json"))
			return true
		}
		return false
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Track, "1001", "us"))
	if err != nil || len(r.Tracks) == 0 || r.Tracks[0].Title == "" || r.Tracks[0].AlbumArtist != "" {
		t.Fatalf("err=%v %+v", err, r)
	}
}

func TestApplePlaylist(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/playlists/pl.f4d106fed2bd41149aaacabb233eb5eb":
			w.Write(apRead(t, "playlist_head.json"))
		case "/v1/catalog/us/playlists/pl.f4d106fed2bd41149aaacabb233eb5eb/tracks":
			off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			if off == 0 {
				writeJSON(w, map[string]any{"data": apSongs(t, 1, 3), "next": "/v1/catalog/us/playlists/pl.f4d106fed2bd41149aaacabb233eb5eb/tracks?offset=3"})
			} else {
				w.WriteHeader(500) // second page fails: partial, flagged
			}
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Playlist, "pl.f4d106fed2bd41149aaacabb233eb5eb", "us"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Today’s Hits" || r.Artist != "Apple Music Hits" || len(r.Tracks) != 3 || !r.Truncated || r.Note == "" {
		t.Fatalf("%+v", r)
	}
	if r.Service != links.Apple || r.Kind != links.Playlist {
		t.Fatal("service/kind not stamped")
	}
}

func TestApplePlaylistFullAndMissing(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/playlists/pl.f4d106fed2bd41149aaacabb233eb5eb":
			w.Write(apRead(t, "playlist_head.json"))
		case "/v1/catalog/us/playlists/pl.f4d106fed2bd41149aaacabb233eb5eb/tracks":
			writeJSON(w, map[string]any{"data": append(apSongs(t, 1, 2), map[string]any{"id": "9", "type": "music-videos", "attributes": map[string]any{"name": "V", "artistName": "A"}})})
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Playlist, "pl.f4d106fed2bd41149aaacabb233eb5eb", "us"))
	if err != nil || len(r.Tracks) != 2 || r.Truncated {
		t.Fatalf("err=%v %+v", err, r)
	}
	if _, err := f.apple().Load(context.Background(), apLink(links.Playlist, "pl.nope", "us")); err == nil {
		t.Fatal("a missing playlist must be an error")
	}
	if _, err := f.apple().Load(context.Background(), apLink(links.Album, "../x", "us")); err == nil {
		t.Fatal("bad id must be refused")
	}
}

func TestAppleToken401Refreshes(t *testing.T) {
	f := newApFake(t)
	var calls atomic.Int32
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		if calls.Add(1) == 1 {
			w.WriteHeader(401)
			return true
		}
		writeJSON(w, map[string]any{"data": []any{apSong(t, 1)}})
		return true
	}
	if _, err := f.apple().Load(context.Background(), apLink(links.Track, "1001", "us")); err != nil {
		t.Fatal(err)
	}
	if f.tokens.Load() != 2 {
		t.Fatalf("tokens = %d, want a refetch after the 401", f.tokens.Load())
	}
}

func TestAppleAlbumRealPages(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/albums/1499378108":
			w.Write(apRead(t, "album_p1.json"))
		case "/v1/catalog/us/albums/1499378108/tracks":
			p := apMap(t, "album_p2.json")
			delete(p, "next") // the real page points at offset=6; end the album here
			writeJSON(w, p)
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "1499378108", "us"))
	if err != nil || len(r.Tracks) != 6 || r.Truncated {
		t.Fatalf("err=%v tracks=%d", err, len(r.Tracks))
	}
	seen := map[string]bool{}
	for _, tr := range r.Tracks {
		if seen[tr.Title] || tr.ISRC == "" || tr.Explicit == nil {
			t.Fatalf("duplicate or incomplete row %+v", tr)
		}
		seen[tr.Title] = true
	}
	if r.Date != "2020-03-20" || r.Tracks[0].Year != 2020 {
		t.Fatalf("date %q year %d", r.Date, r.Tracks[0].Year)
	}
}

func TestApplePlaylistRealPages(t *testing.T) {
	const pl = "pl.f4d106fed2bd41149aaacabb233eb5eb"
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/playlists/" + pl:
			w.Write(apRead(t, "playlist_head.json"))
		case "/v1/catalog/us/playlists/" + pl + "/tracks":
			if r.URL.Query().Get("offset") == "" {
				w.Write(apRead(t, "playlist_p1.json"))
				return true
			}
			p := apMap(t, "playlist_p2.json")
			delete(p, "next")
			writeJSON(w, p)
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Playlist, pl, "us"))
	if err != nil || len(r.Tracks) != 6 || r.Truncated {
		t.Fatalf("err=%v tracks=%d", err, len(r.Tracks))
	}
	if r.Tracks[0].ArtURL == "" || r.Tracks[0].ISRC == "" {
		t.Fatalf("%+v", r.Tracks[0])
	}
}

func TestAppleCapTrimsLastPage(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/albums/1499378108":
			writeJSON(w, map[string]any{"data": []any{apHead(t, apSongs(t, 1, 3000), "/v1/catalog/us/albums/1499378108/tracks?offset=3000")}})
		case "/v1/catalog/us/albums/1499378108/tracks":
			writeJSON(w, map[string]any{"data": apSongs(t, 3001, 5500)})
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "1499378108", "us"))
	if err != nil || len(r.Tracks) != 5000 || !r.Truncated || r.Note == "" {
		t.Fatalf("err=%v tracks=%d truncated=%v", err, len(r.Tracks), r.Truncated)
	}
}

func TestAppleSplitArtists(t *testing.T) {
	for in, want := range map[string]string{
		"KAROL G, Judeline & rusowsky": "KAROL G|Judeline|rusowsky",
		"A feat. B":                    "A|B",
		"A ft. B and C":                "A|B|C",
		"The Weeknd":                   "The Weeknd",
	} {
		if got := strings.Join(splitArtists(in), "|"); got != want {
			t.Fatalf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestAppleLookupStopsOnServerError(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/lookup" {
			w.WriteHeader(500)
			return true
		}
		return false
	}
	if _, err := f.apple().Load(context.Background(), apLink(links.Track, "1001", "us")); err == nil {
		t.Fatal("want an error")
	}
	n := 0
	for _, p := range f.paths {
		if strings.HasPrefix(p, "/lookup") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d lookups after a 500, want 1", n)
	}
}
