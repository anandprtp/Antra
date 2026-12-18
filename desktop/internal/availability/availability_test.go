package availability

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
)

type sleeps struct {
	mu sync.Mutex
	d  []time.Duration
}

func (s *sleeps) sleep(_ context.Context, d time.Duration) error {
	s.mu.Lock()
	s.d = append(s.d, d)
	s.mu.Unlock()
	return nil
}

func spTrack(playable bool) map[string]any {
	return map[string]any{"track": map[string]any{"playability": map[string]any{"playable": playable}}}
}

func spAlbumJSON(playable ...bool) SpAlbum {
	items := []any{}
	for _, p := range playable {
		items = append(items, spTrack(p))
	}
	raw, _ := json.Marshal(map[string]any{
		"name": "Hot Fuss", "label": "Island",
		"artists":  map[string]any{"items": []any{map[string]any{"profile": map[string]any{"name": "The Killers"}}}},
		"coverArt": map[string]any{"sources": []any{map[string]any{"url": "https://i.scdn.co/small", "width": 64, "height": 64}, map[string]any{"url": "https://i.scdn.co/big", "width": 640, "height": 640}}},
		"tracksV2": map[string]any{"items": items, "totalCount": len(items)},
	})
	var a SpAlbum
	json.Unmarshal(raw, &a)
	return a
}

func stateOf(a Availability) map[string]string {
	m := map[string]string{}
	for _, c := range a.Countries {
		m[c.Code] = c.State
	}
	return m
}

func TestUnsupported(t *testing.T) {
	for _, l := range []string{"https://music.apple.com/us/album/x/123", "https://open.spotify.com/track/003vvx7Niy0yvhvHt4a68B",
		"https://www.deezer.com/en/playlist/908622995", "not a link"} {
		if _, err := Lookup(context.Background(), l); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: err %v, want ErrUnsupported", l, err)
		}
	}
}

func TestSpotifyStates(t *testing.T) {
	var sl sleeps
	c := Client{Markets: []string{"US", "GB", "DE", "FR"}, Sleep: sl.sleep, SpotifyWeb: "https://127.0.0.1:1",
		Album: func(_ context.Context, id, market string) (SpAlbum, error) {
			if id != "4OHNH3sDzIxnmUADXzv2kT" {
				t.Errorf("id %q", id)
			}
			switch market {
			case "US":
				return spAlbumJSON(true, true), nil
			case "GB":
				return spAlbumJSON(true, false), nil
			case "DE":
				return spAlbumJSON(false, false), nil
			}
			return SpAlbum{}, errors.New("boom")
		}}
	a, err := c.Lookup(context.Background(), "https://open.spotify.com/album/4OHNH3sDzIxnmUADXzv2kT")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"US": "ok", "GB": "warn", "DE": "muted", "FR": "missing"}
	if got := stateOf(a); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("states %v, want %v", got, want)
	}
	if a.Title != "Hot Fuss" || a.Artist != "The Killers" || a.Label != "Island" || a.ArtURL != "https://i.scdn.co/big" {
		t.Fatalf("header %+v", a)
	}
	if a.Countries[len(a.Countries)-1].Code != "US" || a.Countries[len(a.Countries)-1].Name != "United States" {
		t.Fatalf("order/name %+v", a.Countries)
	}
	if len(a.Notes) == 0 {
		t.Fatal("no notes")
	}
}

// A track list with no playability falls back to the album's own flag.
func TestSpotifyAlbumPlayability(t *testing.T) {
	var a SpAlbum
	json.Unmarshal([]byte(`{"playability":{"playable":true},"tracksV2":{"items":[{"track":{}}]}}`), &a)
	if spotifyState(a) != "ok" {
		t.Fatal("album playable not ok")
	}
	if spotifyState(SpAlbum{}) != "muted" {
		t.Fatal("unknown not muted")
	}
}

func TestSpotifyHTMLFallback(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/album/4OHNH3sDzIxnmUADXzv2kT" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<html><head><meta property="og:restrictions:country:allowed" content="us gb  GB"></head></html>`)
	}))
	defer srv.Close()
	c := Client{HTTP: srv.Client(), SpotifyWeb: srv.URL, Markets: []string{"US", "GB", "DE"},
		Album: func(context.Context, string, string) (SpAlbum, error) { return spAlbumJSON(false), nil }}
	a, err := c.Lookup(context.Background(), "spotify:album:4OHNH3sDzIxnmUADXzv2kT")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(stateOf(a)); got != fmt.Sprint(map[string]string{"US": "ok", "GB": "ok", "DE": "muted"}) {
		t.Fatalf("states %s", got)
	}
}

func TestSpotify429Retried(t *testing.T) {
	var sl sleeps
	calls := 0
	c := Client{Markets: []string{"US"}, Sleep: sl.sleep, SpotifyWeb: "https://127.0.0.1:1",
		Album: func(context.Context, string, string) (SpAlbum, error) {
			if calls++; calls <= 2 {
				return SpAlbum{}, errors.New("spotify: getAlbum: HTTP 429")
			}
			return spAlbumJSON(true), nil
		}}
	a, err := c.Lookup(context.Background(), "https://open.spotify.com/album/4OHNH3sDzIxnmUADXzv2kT")
	if err != nil || stateOf(a)["US"] != "ok" || calls != 3 {
		t.Fatalf("err %v calls %d states %v", err, calls, stateOf(a))
	}
	if fmt.Sprint(sl.d) != "[750ms 1.75s]" {
		t.Fatalf("sleeps %v", sl.d)
	}
}

func deezerServer(t *testing.T, hits map[string]int, limited int, retryAfter string) *httptest.Server {
	var mu sync.Mutex
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		n := hits[r.URL.Path]
		mu.Unlock()
		if r.URL.Path == "/album/302127" && n <= limited {
			w.Header().Set("Retry-After", retryAfter)
			w.WriteHeader(429)
			return
		}
		switch r.URL.Path {
		case "/album/302127":
			fmt.Fprint(w, `{"title":"Discovery","label":"Parlophone","upc":"724384960650","cover_xl":"https://e-cdns-images.dzcdn.net/x.jpg","artist":{"name":"Daft Punk"},"tracks":{"data":[{"id":11}]}}`)
		case "/album/302127/tracks":
			if r.URL.Query().Get("index") != "0" {
				fmt.Fprint(w, `{"data":[]}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":11},{"id":12},{"id":13}],"total":3}`)
		case "/track/11":
			fmt.Fprint(w, `{"available_countries":["US","GB","DE"]}`)
		case "/track/12":
			fmt.Fprint(w, `{"available_countries":["us","GB"]}`)
		case "/track/13":
			fmt.Fprint(w, `{"error":{"code":800,"message":"no data"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestDeezer(t *testing.T) {
	hits := map[string]int{}
	srv := deezerServer(t, hits, 0, "")
	defer srv.Close()
	c := Client{HTTP: srv.Client(), DeezerAPI: srv.URL}
	a, err := c.Lookup(context.Background(), "https://www.deezer.com/en/album/302127")
	if err != nil {
		t.Fatal(err)
	}
	// Track 13 has no data (error 800, a definite answer): left out of the intersection, as the Python did.
	if got := fmt.Sprint(stateOf(a)); got != fmt.Sprint(map[string]string{"US": "ok", "GB": "ok", "DE": "warn"}) {
		t.Fatalf("states %s", got)
	}
	if a.Title != "Discovery" || a.Artist != "Daft Punk" || a.UPC != "724384960650" || !strings.HasPrefix(a.ArtURL, "https://") {
		t.Fatalf("header %+v", a)
	}
}

func TestDeezer429(t *testing.T) {
	for _, c := range []struct {
		limited int
		after   string
		want    string
		ok      bool
	}{{1, "3", "[3s]", true}, {2, "30", "[5s 5s]", true}, {3, "1", "[1s 1s]", false}} {
		hits := map[string]int{}
		srv := deezerServer(t, hits, c.limited, c.after)
		var sl sleeps
		cl := Client{HTTP: srv.Client(), DeezerAPI: srv.URL, Sleep: sl.sleep}
		_, err := cl.Lookup(context.Background(), "https://www.deezer.com/album/302127")
		srv.Close()
		if (err == nil) != c.ok || fmt.Sprint(sl.d) != c.want {
			t.Errorf("%+v: err %v sleeps %v", c, err, sl.d)
		}
		if !c.ok && hits["/album/302127"] != 3 {
			t.Errorf("%d album requests, want 3", hits["/album/302127"])
		}
	}
}

func TestHTTPSOnly(t *testing.T) {
	c := Client{DeezerAPI: "http://127.0.0.1:1"}
	if _, err := c.Lookup(context.Background(), "https://www.deezer.com/album/1"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("err %v", err)
	}
}

// quotaServer answers track 12 with Deezer's quota error (HTTP 200, error code 4) quotaTimes times.
func quotaServer(quotaTimes int, maxParallel *int) *httptest.Server {
	var mu sync.Mutex
	n, cur := 0, 0
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cur++
		*maxParallel = max(*maxParallel, cur)
		mu.Unlock()
		defer func() { mu.Lock(); cur--; mu.Unlock() }()
		time.Sleep(5 * time.Millisecond)
		switch r.URL.Path {
		case "/album/9":
			fmt.Fprint(w, `{"title":"Q","artist":{"name":"A"}}`)
		case "/album/9/tracks":
			fmt.Fprint(w, `{"data":[{"id":11},{"id":12},{"id":13}],"total":3}`)
		case "/track/11", "/track/13":
			fmt.Fprint(w, `{"available_countries":["US","GB","DE"]}`)
		case "/track/12":
			mu.Lock()
			n++
			q := n <= quotaTimes
			mu.Unlock()
			if q {
				fmt.Fprint(w, `{"error":{"type":"Exception","message":"Quota limit exceeded","code":4}}`)
				return
			}
			fmt.Fprint(w, `{"available_countries":["US"]}`)
		}
	}))
}

func TestDeezerQuota(t *testing.T) {
	// Once: waited for and retried, so the answer is complete and sequential.
	par := 0
	srv := quotaServer(1, &par)
	var sl sleeps
	a, err := Client{HTTP: srv.Client(), DeezerAPI: srv.URL, Sleep: sl.sleep}.Lookup(context.Background(), "https://www.deezer.com/album/9")
	srv.Close()
	if err != nil || fmt.Sprint(stateOf(a)) != fmt.Sprint(map[string]string{"US": "ok", "GB": "warn", "DE": "warn"}) || len(sl.d) != 1 {
		t.Fatalf("once: %v %v sleeps %v", err, stateOf(a), sl.d)
	}
	if par != 1 {
		t.Fatalf("%d Deezer requests at once, want 1 (sequential, as the Python)", par)
	}
	// Always: track 12 stays unknown, so no country may claim the whole album.
	srv = quotaServer(1000, &par)
	a, err = Client{HTTP: srv.Client(), DeezerAPI: srv.URL, Sleep: sl.sleep}.Lookup(context.Background(), "https://www.deezer.com/album/9")
	srv.Close()
	if err != nil {
		t.Fatal(err)
	}
	for cc, s := range stateOf(a) {
		if s == "ok" {
			t.Fatalf("%s shown as the whole album while a track is unknown: %v", cc, stateOf(a))
		}
	}
	if !strings.Contains(strings.Join(a.Notes, " "), "incomplete") {
		t.Fatalf("notes %q do not say the answer is incomplete", a.Notes)
	}
}

// Deezer reports every territory: none may show as a bare code (QA: AF, AI, AQ, AS, BQ did).
func TestEveryTerritoryNamed(t *testing.T) {
	for _, c := range []string{"AF", "AI", "AQ", "AS", "BQ", "CW", "GL", "RE", "US", "XK"} {
		if countryNames[c] == "" && isoNames[c] == "" {
			t.Errorf("%s has no name", c)
		}
	}
	if isoNames["EZ"] != "" || isoNames["UN"] != "" {
		t.Error("groupings are not territories")
	}
}
