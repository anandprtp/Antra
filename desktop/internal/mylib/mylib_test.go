package mylib

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// spFake is a fake open.spotify.com + clienttoken + api-partner for one user.
type spFake struct {
	srv   *httptest.Server
	mu    sync.Mutex
	ops   []string
	liked int // liked songs on the server
	spdc  string
}

func newSpFake(t *testing.T) *spFake {
	f := &spFake{liked: 120, spdc: "AQfakecookie"}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "sp_dc="+f.spdc {
			writeJSON(w, map[string]any{"accessToken": "anon", "isAnonymous": true})
			return
		}
		writeJSON(w, map[string]any{"accessToken": "usertok", "isAnonymous": false, "clientId": "cid",
			"accessTokenExpirationTimestampMs": time.Now().Add(time.Hour).UnixMilli()})
	})
	mux.HandleFunc("/v1/clienttoken", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"response_type": "RESPONSE_GRANTED_TOKEN_RESPONSE", "granted_token": map[string]string{"token": "ct"}})
	})
	mux.HandleFunc("/pathfinder/v1/query", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Op   string         `json:"operationName"`
			Vars map[string]any `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		if r.Header.Get("Authorization") != "Bearer usertok" || r.Header.Get("client-token") != "ct" {
			http.Error(w, "no", 401)
			return
		}
		f.mu.Lock()
		f.ops = append(f.ops, b.Op)
		f.mu.Unlock()
		writeJSON(w, map[string]any{"data": f.answer(b.Op, b.Vars)})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func num(v any) int { n, _ := v.(float64); return int(n) }

func (f *spFake) answer(op string, vars map[string]any) any {
	off, lim := num(vars["offset"]), num(vars["limit"])
	switch op {
	case "profileAttributes":
		return map[string]any{"me": map[string]any{"profile": map[string]any{"name": "Test User", "username": "tu"}}}
	case "fetchLibraryTracks":
		var items []any
		for i := off; i < off+lim && i < f.liked; i++ {
			if i == 3 {
				items = append(items, nil) // a null item is skipped
				continue
			}
			items = append(items, map[string]any{"track": map[string]any{"_uri": fmt.Sprintf("spotify:track:%022d", i), "data": map[string]any{
				"name": fmt.Sprintf("Song %d", i), "artists": map[string]any{"items": []any{map[string]any{"profile": map[string]any{"name": "Artist"}}}},
				"albumOfTrack": map[string]any{"name": "Album", "coverArt": map[string]any{"sources": []any{map[string]any{"url": "https://i.scdn.co/a"}}},
					"date": map[string]any{"isoString": "2020-05-01T00:00:00Z"}},
				"trackDuration": map[string]any{"totalMilliseconds": 200000}, "contentRating": map[string]any{"label": "EXPLICIT"}}}})
		}
		return map[string]any{"me": map[string]any{"library": map[string]any{"tracks": map[string]any{"totalCount": f.liked, "items": items}}}}
	case "libraryV3":
		filt := fmt.Sprint(vars["filters"])
		var items []any
		add := func(d map[string]any) { items = append(items, map[string]any{"item": map[string]any{"data": d}}) }
		switch {
		case strings.Contains(filt, "Playlists") && vars["folderUri"] == nil:
			if off == 0 {
				for i := 0; i < 49; i++ {
					add(map[string]any{"__typename": "Playlist", "uri": fmt.Sprintf("spotify:playlist:p%021d", i), "name": fmt.Sprintf("List %02d", i),
						"ownerV2": map[string]any{"data": map[string]any{"username": "me"}}, "content": map[string]any{"totalCount": 7}})
				}
				items = append(items, nil) // null element: page still counts 50
			} else if off == 50 {
				add(map[string]any{"__typename": "Folder", "uri": "spotify:user:me:folder:f1"})
				add(map[string]any{"__typename": "Playlist", "uri": "spotify:playlist:dw0000000000000000000a", "name": "Discover Weekly",
					"ownerV2": map[string]any{"data": map[string]any{"username": "spotify"}}})
			}
		case strings.Contains(filt, "Playlists"):
			add(map[string]any{"__typename": "Playlist", "uri": "spotify:playlist:infolder00000000000000", "name": "In Folder"})
		case strings.Contains(filt, "Albums") && off == 0:
			add(map[string]any{"__typename": "Album", "uri": "spotify:album:al0000000000000000000a", "name": "An Album",
				"artists": map[string]any{"items": []any{map[string]any{"profile": map[string]any{"name": "X"}}}}, "date": map[string]any{"year": 2001}})
		case strings.Contains(filt, "Artists") && off == 0:
			add(map[string]any{"__typename": "Artist", "uri": "spotify:artist:ar0000000000000000000a", "profile": map[string]any{"name": "Someone"}})
		}
		return map[string]any{"me": map[string]any{"libraryV3": map[string]any{"items": items}}}
	}
	return nil
}

func (f *spFake) client(spdc string) Spotify {
	return Spotify{S: &meta.Spotify{SpDC: spdc, Web: f.srv.URL, API: f.srv.URL, ClientTokenBase: f.srv.URL, SPClient: f.srv.URL}}
}

func TestSpotifyLibrary(t *testing.T) {
	f := newSpFake(t)
	lib, err := f.client(f.spdc).Library(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if lib.LikedCount != 120 {
		t.Fatalf("liked %d", lib.LikedCount)
	}
	if len(lib.Playlists) != 51 || lib.Playlists[0].Name != "Discover Weekly" || !lib.Playlists[0].Algorithmic ||
		lib.Playlists[1].URL != "https://open.spotify.com/playlist/infolder00000000000000" && lib.Playlists[1].Name != "In Folder" {
		t.Fatalf("playlists %d %+v", len(lib.Playlists), lib.Playlists[:2])
	}
	var found bool
	for _, p := range lib.Playlists {
		if p.Name == "List 00" {
			found = p.TrackCount == 7 && p.URL == "https://open.spotify.com/playlist/p000000000000000000000"
		}
	}
	if !found {
		t.Fatal("track count or url wrong")
	}
	if len(lib.Albums) != 1 || lib.Albums[0].Artists != "X" || lib.Albums[0].Year != 2001 || lib.Albums[0].URL != "https://open.spotify.com/album/al0000000000000000000a" {
		t.Fatalf("albums %+v", lib.Albums)
	}
	if len(lib.Artists) != 1 || lib.Artists[0].URL != "https://open.spotify.com/artist/ar0000000000000000000a" {
		t.Fatalf("artists %+v", lib.Artists)
	}
}

func TestSpotifyLiked(t *testing.T) {
	f := newSpFake(t)
	var last [2]int
	r, err := f.client(f.spdc).Liked(context.Background(), func(d, tot int) { last = [2]int{d, tot} })
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 119 || r.Title != "Liked Songs" || r.Kind != links.Playlist || r.Service != links.Spotify {
		t.Fatalf("%d %q %q", len(r.Tracks), r.Title, r.Kind)
	}
	tr := r.Tracks[0]
	if tr.SpotifyID != "0000000000000000000000" || tr.Artist != "Artist" || tr.Year != 2020 || tr.DurationMs != 200000 ||
		tr.Explicit == nil || !*tr.Explicit || tr.PlaylistName != "Liked Songs" || tr.PlaylistPosition != 1 || r.Tracks[118].PlaylistPosition != 119 {
		t.Fatalf("%+v", tr)
	}
	if last != [2]int{119, 120} {
		t.Fatalf("progress %v", last)
	}
	if !strings.Contains(strings.Join(f.ops, ","), "fetchLibraryTracks,fetchLibraryTracks,fetchLibraryTracks") {
		t.Fatalf("not paged: %v", f.ops)
	}
}

func TestSpotifyName(t *testing.T) {
	f := newSpFake(t)
	if n, err := f.client(f.spdc).Name(context.Background()); err != nil || n != "Test User" {
		t.Fatalf("%q %v", n, err)
	}
	if _, err := f.client("AQwrong").Name(context.Background()); err == nil {
		t.Fatal("bad cookie validated")
	}
}

// --- Apple ---

type apFake struct {
	srv       *httptest.Server
	mu        sync.Mutex
	urls      []string
	reject400 bool // refuse include= and big limits like some accounts
	rejectAll bool // refuse every variant with 400
	bearer    string
	hits      atomic.Int32
}

const fakeJWT = "eyJhbGciOiJIUzI1NiJ9.eyJleHAiOjQxMDI0NDQ4MDB9.c2ln"

func newApFake(t *testing.T) *apFake {
	f := &apFake{bearer: "Bearer " + fakeJWT}
	mux := http.NewServeMux()
	mux.HandleFunc("/us/browse", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<script src="/assets/index-1.js"></script>`)
	})
	mux.HandleFunc("/assets/index-1.js", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `x="%s"`, fakeJWT) })
	mux.HandleFunc("/v1/me/library/", func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		f.mu.Lock()
		f.urls = append(f.urls, r.URL.RequestURI())
		f.mu.Unlock()
		if r.Header.Get("Authorization") != f.bearer || r.Header.Get("Music-User-Token") != "usertoken-fake" {
			w.WriteHeader(401)
			return
		}
		q := r.URL.Query()
		if f.rejectAll || f.reject400 && (q.Get("include") != "" || q.Get("limit") == "100") {
			w.WriteHeader(400)
			writeJSON(w, map[string]any{"errors": []any{map[string]string{"title": "Invalid Parameter", "detail": "bad include"}}})
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/v1/me/library")
		song := func(i int) map[string]any {
			return map[string]any{"id": fmt.Sprintf("i.%d", i), "type": "library-songs", "attributes": map[string]any{
				"name": fmt.Sprintf("S%d", i), "artistName": "A & B", "albumName": "Al", "durationInMillis": 1000,
				"releaseDate": "2019-01-02", "playParams": map[string]any{"id": fmt.Sprintf("i.%d", i)}},
				"relationships": map[string]any{"catalog": map[string]any{"data": []any{map[string]any{"id": "123", "attributes": map[string]any{"isrc": "USAAA1234567"}}}}}}
		}
		switch {
		case p == "/songs" && q.Get("limit") == "1":
			writeJSON(w, map[string]any{"data": []any{song(0)}, "meta": map[string]any{"total": 3}})
		case p == "/songs" && q.Get("offset") == "":
			writeJSON(w, map[string]any{"data": []any{song(0), song(1), map[string]any{"attributes": map[string]any{}}}, "next": "/v1/me/library/songs?offset=2"})
		case p == "/songs":
			writeJSON(w, map[string]any{"data": []any{song(2)}})
		case p == "/playlists":
			writeJSON(w, map[string]any{"data": []any{
				map[string]any{"id": "p.mine", "attributes": map[string]any{"name": "Mine", "trackCount": 2}},
				map[string]any{"id": "p.algo", "attributes": map[string]any{"name": "Favorites Mix", "curatorName": "Apple Music"}}}})
		case p == "/playlists/p.mine":
			writeJSON(w, map[string]any{"data": []any{map[string]any{"attributes": map[string]any{"name": "Mine"}}}})
		case p == "/playlists/p.mine/tracks":
			writeJSON(w, map[string]any{"data": []any{song(5)}})
		default:
			w.WriteHeader(404)
		}
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *apFake) client() Apple {
	return Apple{A: &meta.Apple{Web: f.srv.URL, AMPBase: f.srv.URL, UserToken: "usertoken-fake"}, Storefront: "us"}
}

func TestAppleLibraryAndSongs(t *testing.T) {
	f := newApFake(t)
	a := f.client()
	lib, err := a.Library(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if lib.SongsCount != 3 || len(lib.Playlists) != 2 || lib.Playlists[0].Name != "Favorites Mix" || !lib.Playlists[0].Algorithmic ||
		lib.Playlists[1].URL != "apple-music://library/playlist/p.mine" || lib.Playlists[1].TrackCount != 2 {
		t.Fatalf("%+v", lib)
	}
	r, err := a.Songs(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 3 || r.Tracks[2].Title != "S2" || r.Tracks[0].ISRC != "USAAA1234567" || r.Tracks[0].Year != 2019 ||
		len(r.Tracks[0].Artists) != 2 || r.Kind != links.Playlist || r.Tracks[1].PlaylistPosition != 2 {
		t.Fatalf("%+v", r.Tracks)
	}
	if !strings.Contains(strings.Join(f.urls, " "), "include=catalog") {
		t.Fatalf("no include=catalog: %v", f.urls)
	}
	for _, u := range f.urls {
		if strings.Contains(u, "/v1/me/library/v1/") {
			t.Fatalf("next link doubled: %s", u)
		}
	}
	p, err := a.Playlist(context.Background(), "p.mine", nil)
	if err != nil || p.Title != "Mine" || len(p.Tracks) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := a.Playlist(context.Background(), "../x", nil); err == nil {
		t.Fatal("bad id accepted")
	}
}

func TestApple400Relaxation(t *testing.T) {
	f := newApFake(t)
	f.reject400 = true
	r, err := f.client().Songs(context.Background(), nil)
	if err != nil || len(r.Tracks) != 3 {
		t.Fatalf("%d %v", len(r.Tracks), err)
	}
	if !strings.Contains(strings.Join(f.urls, " "), "limit=25") {
		t.Fatalf("not relaxed: %v", f.urls)
	}
	// every variant refused: a readable error with Apple's detail and no token
	f2 := newApFake(t)
	f2.rejectAll = true
	a := f2.client()
	n := f2.hits.Load()
	_, err = a.get(context.Background(), "/songs", map[string]string{"limit": "100", "include": "catalog"})
	if got := f2.hits.Load() - n; got != 4 {
		t.Fatalf("%d requests, want the original and 3 plainer ones", got)
	}
	if err == nil || (!strings.Contains(err.Error(), "bad include") || strings.Contains(err.Error(), "usertoken-fake") || strings.Contains(err.Error(), fakeJWT)) {
		t.Fatalf("error %q", err)
	}
}

func TestAppleErrorIsReadable(t *testing.T) {
	f := newApFake(t)
	f.bearer = "Bearer other" // the scraped token is refused
	a := f.client()
	_, err := a.Library(context.Background())
	if err == nil || !strings.Contains(err.Error(), "expired") || strings.Contains(err.Error(), "usertoken-fake") {
		t.Fatalf("%v", err)
	}
	// the stored dev token (C7-R5) is used when the scraped one is refused
	a.DevToken = "Bearer other"
	if _, err := a.Library(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestAppleCredentialStaysOnItsHost(t *testing.T) {
	f := newApFake(t)
	a := f.client()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("credential sent elsewhere") }))
	defer other.Close()
	if _, err := a.get(context.Background(), other.URL+"/v1/me/library/songs", nil); err == nil {
		t.Fatal("foreign next link followed")
	}
}

func TestSpotifyCredentialStaysOnItsHost(t *testing.T) {
	var hit atomic.Int32
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit.Add(1) }))
	defer b.Close()
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, b.URL+r.URL.RequestURI(), 302) }))
	defer a.Close()
	s := Spotify{S: &meta.Spotify{SpDC: "AQfakecookie", Web: a.URL, API: a.URL, ClientTokenBase: a.URL, SPClient: a.URL}}
	if _, err := s.Name(context.Background()); err == nil || hit.Load() != 0 {
		t.Fatalf("redirect followed to another host: %v hits=%d", err, hit.Load())
	}
}

func TestAppleDetailRedactsBeforeCut(t *testing.T) {
	tok := "SECRETTOKENabcdefghijklmnopqrstuvwxyz"
	body, _ := json.Marshal(map[string]any{"errors": []any{map[string]string{"title": strings.Repeat("é", 145), "detail": tok}}})
	d := appleDetail(body, []string{tok})
	if strings.Contains(d, tok[:6]) {
		t.Fatalf("token prefix left: %q", d)
	}
	if !utf8.ValidString(d) || len(d) > 300 {
		t.Fatalf("bad cut: %d bytes, valid=%v", len(d), utf8.ValidString(d))
	}
}
