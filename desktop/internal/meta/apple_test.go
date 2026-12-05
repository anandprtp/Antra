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

func (f *apFake) apple() *Apple { return &Apple{Web: f.srv.URL, AMP: f.srv.URL, ITunes: f.srv.URL} }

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
		if r.URL.Path == "/v1/catalog/us/albums/555" {
			head := apMap(t, "album_head.json")
			head["relationships"] = map[string]any{"tracks": map[string]any{
				"data": apSongs(t, 1, per), "next": "/v1/catalog/us/albums/555/tracks?offset=100"}}
			writeJSON(w, map[string]any{"data": []any{head}})
			return true
		}
		if r.URL.Path == "/v1/catalog/us/albums/555/tracks" {
			off, _ = strconv.Atoi(r.URL.Query().Get("offset"))
			end := min(off+per, total)
			pg := map[string]any{"data": apSongs(t, off+1, end)}
			if end < total {
				pg["next"] = fmt.Sprintf("/v1/catalog/us/albums/555/tracks?offset=%d", end)
			}
			writeJSON(w, pg)
			return true
		}
		return false
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "555", "us"))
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
	if r.Title != "Big Box" || r.Tracks[0].Album != "Big Box" || r.Tracks[0].ISRC != "USABC2000001" ||
		r.Tracks[0].ArtURL == "" || strings.Contains(r.Tracks[0].ArtURL, "{") {
		t.Fatalf("album fields: %+v", r.Tracks[0])
	}
}

func TestAppleAlbumPartialPageFallsBackToLookup(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/albums/555":
			head := apMap(t, "album_head.json")
			head["relationships"] = map[string]any{"tracks": map[string]any{
				"data": apSongs(t, 1, 100), "next": "/v1/catalog/us/albums/555/tracks?offset=100"}}
			writeJSON(w, map[string]any{"data": []any{head}})
		case "/v1/catalog/us/albums/555/tracks":
			w.WriteHeader(500)
		case "/lookup":
			w.Write(apRead(t, "itunes_album.json"))
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "555", "us"))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 2 || r.Tracks[0].Title != "One" || r.Tracks[0].Album != "Big Box" {
		t.Fatalf("want the 2-track lookup answer, not the 100-track partial: %d %+v", len(r.Tracks), r.Tracks)
	}
	if r.Tracks[1].Explicit == nil || !*r.Tracks[1].Explicit || r.Tracks[0].Explicit == nil || *r.Tracks[0].Explicit {
		t.Fatal("iTunes explicitness not read")
	}
}

func TestAppleAlbumRepeatedPageIsNotAWalk(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/albums/555":
			head := apMap(t, "album_head.json")
			head["relationships"] = map[string]any{"tracks": map[string]any{
				"data": apSongs(t, 1, 3), "next": "/v1/catalog/us/albums/555/tracks?offset=3"}}
			writeJSON(w, map[string]any{"data": []any{head}})
		case "/v1/catalog/us/albums/555/tracks": // ignores offset, same page forever
			writeJSON(w, map[string]any{"data": apSongs(t, 1, 3), "next": "/v1/catalog/us/albums/555/tracks?offset=3"})
		case "/lookup":
			w.Write(apRead(t, "itunes_album.json"))
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Album, "555", "us"))
	if err != nil || len(r.Tracks) != 2 {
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
			writeJSON(w, map[string]any{"data": []any{apSong(t, 1)}})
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
	if tr.ISRC != "USABC2000001" || tr.Explicit == nil || !*tr.Explicit || tr.Year != 2020 ||
		tr.PreviewURL == "" || tr.Source != "apple" || tr.DurationMs != 201000 {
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
	if err != nil || len(r.Tracks) == 0 || r.Tracks[0].Title != "One" {
		t.Fatalf("err=%v %+v", err, r)
	}
}

func TestApplePlaylist(t *testing.T) {
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v1/catalog/us/playlists/pl.abc":
			writeJSON(w, map[string]any{"data": []any{apMap(t, "playlist_head.json")}})
		case "/v1/catalog/us/playlists/pl.abc/tracks":
			off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			if off == 0 {
				writeJSON(w, map[string]any{"data": apSongs(t, 1, 3), "next": "/v1/catalog/us/playlists/pl.abc/tracks?offset=3"})
			} else {
				w.WriteHeader(500) // second page fails: partial, flagged
			}
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Playlist, "pl.abc", "us"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Mix" || r.Artist != "Apple Music" || len(r.Tracks) != 3 || !r.Truncated || r.Note == "" {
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
		case "/v1/catalog/us/playlists/pl.abc":
			writeJSON(w, map[string]any{"data": []any{apMap(t, "playlist_head.json")}})
		case "/v1/catalog/us/playlists/pl.abc/tracks":
			writeJSON(w, map[string]any{"data": append(apSongs(t, 1, 2), map[string]any{"id": "9", "type": "music-videos", "attributes": map[string]any{"name": "V", "artistName": "A"}})})
		default:
			return false
		}
		return true
	}
	r, err := f.apple().Load(context.Background(), apLink(links.Playlist, "pl.abc", "us"))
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
