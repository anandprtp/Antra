package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

const newSearchHash = "5555666677778888999900001111222233334444555566667777888899990000"

// spUserFake serves the token endpoint (anonymous and sp_dc), clienttoken, both
// pathfinder versions, the web player index, a main bundle with the lazy chunk
// map, and the search chunk.
type spUserFake struct {
	srv       *httptest.Server
	mu        sync.Mutex
	cookies   []string // Cookie header of every /api/token call
	reasons   []string
	v1Hdr     []string // client-token header seen on /pathfinder/v1
	v1Method  string
	chunkHits int
	search    func(hash string) (int, string)
}

func newSpUserFake(t *testing.T) *spUserFake {
	f := &spUserFake{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.cookies = append(f.cookies, r.Header.Get("Cookie"))
		f.reasons = append(f.reasons, r.URL.Query().Get("reason"))
		f.mu.Unlock()
		exp := time.Now().Add(time.Hour).UnixMilli()
		switch r.Header.Get("Cookie") {
		case "":
			writeJSON(w, map[string]any{"accessToken": "anontok", "isAnonymous": true, "accessTokenExpirationTimestampMs": exp})
		case "sp_dc=x":
			writeJSON(w, map[string]any{"accessToken": "usertok", "isAnonymous": false, "clientId": "cid", "accessTokenExpirationTimestampMs": exp})
		default:
			writeJSON(w, map[string]any{"accessToken": "anon2", "isAnonymous": true, "accessTokenExpirationTimestampMs": exp})
		}
	})
	mux.HandleFunc("/v1/clienttoken", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ClientData struct {
				ClientID string `json:"client_id"`
			} `json:"client_data"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		if r.Method != http.MethodPost || b.ClientData.ClientID != "cid" {
			http.Error(w, "bad", 400)
			return
		}
		writeJSON(w, map[string]any{"response_type": "RESPONSE_GRANTED_TOKEN_RESPONSE", "granted_token": map[string]any{"token": "ctok"}})
	})
	mux.HandleFunc("/pathfinder/v1/query", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.v1Hdr, f.v1Method = append(f.v1Hdr, r.Header.Get("client-token")), r.Method
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer usertok" {
			http.Error(w, "no", 401)
			return
		}
		writeJSON(w, map[string]any{"data": map[string]any{"me": map[string]any{"ok": true}}})
	})
	mux.HandleFunc("/pathfinder/v2/query", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Extensions struct {
				PersistedQuery struct {
					SHA256Hash string `json:"sha256Hash"`
				} `json:"persistedQuery"`
			} `json:"extensions"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		st, s := f.search(body.Extensions.PersistedQuery.SHA256Hash)
		w.WriteHeader(st)
		fmt.Fprint(w, s)
	})
	mux.HandleFunc("/cdn/build/web-player/web-player.abc123.js", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `x=1;n.u=e=>""+(({123:"xpui-routes-search",456:"xpui-other"})[e]||e)+"."+({123:"abcd1234",456:"deadbeef"})[e]+".js";`)
	})
	mux.HandleFunc("/cdn/build/web-player/xpui-routes-search.abcd1234.js", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.chunkHits++
		f.mu.Unlock()
		fmt.Fprintf(w, `let a=new s.l("searchDesktop","query","%s",null);`, newSearchHash)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<script src="%s/cdn/build/web-player/web-player.abc123.js"></script>`, f.srv.URL)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *spUserFake) client(spdc string) *Spotify {
	return &Spotify{HTTP: f.srv.Client(), Web: f.srv.URL, API: f.srv.URL, SPClient: f.srv.URL, ClientTokenBase: f.srv.URL, SpDC: spdc}
}

func TestSpotifyCookieToken(t *testing.T) {
	f := newSpUserFake(t)
	var out map[string]any
	if err := f.client("x").Query(context.Background(), "libraryV3", map[string]any{}, &out, QueryOpts{V1: true, ClientToken: true}); err != nil {
		t.Fatal(err)
	}
	if f.cookies[0] != "sp_dc=x" || f.reasons[0] != "transport" {
		t.Fatalf("cookie %q reason %q", f.cookies[0], f.reasons[0])
	}
	if f.v1Method != http.MethodPost || len(f.v1Hdr) != 1 || f.v1Hdr[0] != "ctok" {
		t.Fatalf("v1 %s %v", f.v1Method, f.v1Hdr)
	}
	err := f.client("expired").Query(context.Background(), "libraryV3", nil, &out, QueryOpts{V1: true})
	if !errors.Is(err, ErrSpotifyCookie) {
		t.Fatalf("want ErrSpotifyCookie, got %v", err)
	}
}

func TestSpotifyAnonNeverSendsCookie(t *testing.T) {
	f := newSpUserFake(t)
	f.search = func(string) (int, string) { return 200, `{"data":{"x":1}}` }
	user, anon := f.client("x"), f.client("")
	var out map[string]any
	user.Query(context.Background(), "searchDesktop", nil, &out, QueryOpts{})
	if err := anon.Query(context.Background(), "searchDesktop", nil, &out, QueryOpts{}); err != nil {
		t.Fatal(err)
	}
	if len(f.cookies) != 2 || f.cookies[0] != "sp_dc=x" || f.cookies[1] != "" || f.reasons[1] != "init" {
		t.Fatalf("cookies %q reasons %q", f.cookies, f.reasons)
	}
}

func TestSpotifyLazyChunkHeal(t *testing.T) {
	f := newSpUserFake(t)
	f.search = func(h string) (int, string) {
		if h == newSearchHash {
			return 200, `{"data":{"searchV2":{"ok":true}}}`
		}
		return 412, `"Invalid query hash"`
	}
	s := f.client("")
	var out struct {
		SearchV2 struct{ OK bool } `json:"searchV2"`
	}
	if err := s.Query(context.Background(), "searchDesktop", map[string]any{"searchTerm": "x"}, &out, QueryOpts{}); err != nil {
		t.Fatal(err)
	}
	if !out.SearchV2.OK || f.chunkHits != 1 {
		t.Fatalf("out %+v chunk hits %d", out, f.chunkHits)
	}
	// the healed hash is kept: no second chunk fetch
	if err := s.Query(context.Background(), "searchDesktop", nil, &out, QueryOpts{}); err != nil || f.chunkHits != 1 {
		t.Fatalf("%v hits %d", err, f.chunkHits)
	}

	g := newSpUserFake(t)
	g.search = func(string) (int, string) { return 412, `"Invalid query hash"` }
	if err := g.client("").Query(context.Background(), "searchDesktop", nil, &out, QueryOpts{}); err == nil {
		t.Fatal("second 412 must be an error")
	}
}

func TestSpotifyDefaultHashes(t *testing.T) {
	want := map[string]string{
		"searchDesktop":             "eef7cc54888d91bdd6802623477873caa3948ae173a0c34fd86827b267e94c03",
		"queryArtistDiscographyAll": "5e07d323febb57b4a56a42abbf781490e58764aa45feb6e3dc0591564fc56599",
		"queryArtistOverview":       "1ac33ddab5d39a3a9c27802774e6d78b9405cc188c6f75aed007df2a32737c72",
		"libraryV3":                 "973e511ca44261fda7eebac8b653155e7caee3675abb4fb110cc1b8c78b091c3",
		"fetchLibraryTracks":        "087278b20b743578a6262c2b0b4bcd20d879c503cc359a2285baf083ef944240",
		"getEpisodeOrChapter":       "8a62dbdeb7bd79605d7d68b01bcdf83f08bc6c6287ee1665ba012c748a4cf1f3",
		"queryPodcastEpisodes":      "8e2826c5993383566cc08bf9f5d3301b69513c3f6acb8d706286855e57bf44b2",
	}
	for op, h := range want {
		if spotifyHashes[op] != h {
			t.Errorf("%s: %q", op, spotifyHashes[op])
		}
	}
}

func TestAppleUserToken(t *testing.T) {
	f := newApFake(t)
	var mut []string
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		mut = append(mut, r.URL.Path+"|"+r.Header.Get("Music-User-Token"))
		writeJSON(w, map[string]any{"data": []any{}})
		return true
	}
	a := f.apple()
	a.UserToken = "FakeUserTok123"
	var out apPage
	if _, err := a.AMP(context.Background(), f.srv.URL+"/v1/me/library/songs?limit=100", &out); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AMP(context.Background(), f.srv.URL+"/v1/catalog/us/songs/1", &out); err != nil {
		t.Fatal(err)
	}
	if len(mut) != 2 || mut[0] != "/v1/me/library/songs|FakeUserTok123" || mut[1] != "/v1/catalog/us/songs/1|" {
		t.Fatalf("%q", mut)
	}
	if _, err := a.AMP(context.Background(), "https://evil.example/v1/me/library/songs", &out); err == nil {
		t.Fatal("foreign host accepted")
	}
	if len(mut) != 2 {
		t.Fatal("foreign host was called")
	}
	tok, err := a.Token(context.Background())
	if err != nil || !strings.HasPrefix(tok, "eyJ") {
		t.Fatalf("%q %v", tok, err)
	}
}

func TestReleaseLinkAndEpisode(t *testing.T) {
	f := newSpFake(t)
	f.query = func(op, hash string, vars map[string]any) (int, any) { return 200, albumPage(t, 0, 2, 2) }
	raw := "https://open.spotify.com/album/1ATL5GLyefJaxhQzSPVrLX"
	l, _ := links.Parse(raw)
	r, err := f.client().Load(context.Background(), l)
	if err != nil || r.Link != raw {
		t.Fatalf("%q %v", r.Link, err)
	}
	tr := Track{Podcast: &Episode{AudioURL: "https://a/e.mp3", GUID: "g", ShowName: "S", Publisher: "P", SpotifyID: "x", Encrypted: true}}
	if tr.Podcast.ShowName != "S" {
		t.Fatal()
	}
}

// redirectTarget is a second server that must never be reached by a credential.
func redirectTarget(t *testing.T) (*httptest.Server, *int32) {
	var hits int32
	mu := sync.Mutex{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		w.WriteHeader(200)
		fmt.Fprint(w, `{"data":[]}`)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestAppleUserTokenNeverFollowsCrossHostRedirect(t *testing.T) {
	evil, hits := redirectTarget(t)
	f := newApFake(t)
	f.handler = func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
		return true
	}
	a := f.apple()
	a.UserToken = "FakeUserTok123"
	var out apPage
	if _, err := a.AMP(context.Background(), f.srv.URL+"/v1/me/library/songs", &out); err == nil {
		t.Fatal("redirect to another host followed")
	}
	if *hits != 0 {
		t.Fatalf("second server got %d requests", *hits)
	}
}

func TestSpotifyCookieNeverFollowsCrossHostRedirect(t *testing.T) {
	evil, hits := redirectTarget(t)
	f := newSpUserFake(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
	})
	f.srv.Config.Handler = mux
	var out map[string]any
	if err := f.client("x").Query(context.Background(), "libraryV3", nil, &out, QueryOpts{V1: true}); err == nil {
		t.Fatal("redirect followed")
	}
	if *hits != 0 {
		t.Fatalf("second server got %d requests", *hits)
	}
}

func TestSpotifyCookieRefusedStatus(t *testing.T) {
	for _, st := range []int{401, 403} {
		f := newSpUserFake(t)
		mux := http.NewServeMux()
		mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", st) })
		f.srv.Config.Handler = mux
		var out map[string]any
		if err := f.client("x").Query(context.Background(), "libraryV3", nil, &out, QueryOpts{V1: true}); !errors.Is(err, ErrSpotifyCookie) {
			t.Errorf("%d: %v", st, err)
		}
	}
	// a server error is not a cookie verdict
	f := newSpUserFake(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", 503) })
	f.srv.Config.Handler = mux
	var out map[string]any
	if err := f.client("x").Query(context.Background(), "libraryV3", nil, &out, QueryOpts{}); err == nil || errors.Is(err, ErrSpotifyCookie) {
		t.Errorf("503: %v", err)
	}
}
