package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/podcast"
)

func gatewayHits(r *rig) (n int) {
	r.fk.Lock()
	defer r.fk.Unlock()
	for _, v := range r.fk.Hits {
		n += v
	}
	return n
}

// TestPodcastJobSkipsGateway: an Apple Podcasts link previews as kind "podcast" and its job
// downloads from the feed without a single gateway request.
func TestPodcastJobSkipsGateway(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	mp3, err := os.ReadFile("internal/tag/testdata/t.mp3")
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/lookup":
			json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"kind": "podcast", "collectionName": "Show", "artistName": "Pub", "feedUrl": srv.URL + "/f.xml"}}})
		case "/f.xml":
			io.WriteString(w, `<rss><channel><item><title>Ep</title><guid>g</guid><pubDate>Fri, 02 Jan 2026 09:00:00 +0000</pubDate><enclosure url="`+srv.URL+`/a.mp3"/></item></channel></rss>`)
		case "/a.mp3":
			w.Write(mp3)
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	old := podcastDepsFor
	defer func() { podcastDepsFor = old }()
	podcastDepsFor = func(*App) podcast.Deps {
		return podcast.Deps{Spotify: &meta.Spotify{HTTP: srv.Client(), Web: srv.URL, API: srv.URL}, HTTP: srv.Client(), Media: srv.Client(),
			Check: func(string) error { return nil }, ITunes: srv.URL}
	}
	before := gatewayHits(r)
	res, err := r.a.PreviewLinks("https://podcasts.apple.com/us/podcast/show/id42")
	if err != nil || len(res.Releases) != 1 || res.Releases[0].Kind != "podcast" {
		t.Fatalf("%+v %v", res, err)
	}
	rv := res.Releases[0]
	if !strings.HasPrefix(rv.Tracks[0].Date, "2026-01-02") { // the episode picker sorts newest first by it
		t.Fatalf("episode date not in the preview: %+v", rv.Tracks[0])
	}
	if err := r.a.DownloadSelection(rv.ID, []string{rv.Tracks[0].RowID}); err != nil {
		t.Fatal(err)
	}
	waitQueue(t, r)
	if e := r.final(rv.Tracks[0].RowID); e.State != "done" {
		t.Fatalf("%+v", e)
	}
	if _, err := os.Stat(filepath.Join(lib, "Podcasts", "Show", "2026-01-02 - Ep.mp3")); err != nil {
		t.Fatal(err)
	}
	if n := gatewayHits(r) - before; n != 0 {
		t.Fatalf("podcast job made %d gateway requests: %v", n, r.fk.Hits)
	}
}

// TestPodcastFailKinds (I2): the two failures a user can act on get their own kind, never "other".
func TestPodcastFailKinds(t *testing.T) {
	for err, want := range map[error]string{
		fmt.Errorf("episode: %w", podcast.ErrNeedsSpotify): "needs_spotify",
		fmt.Errorf("save: %w", podcast.ErrTooLarge):        "too_large",
		errors.New("dial tcp: EOF"):                        "other",
	} {
		if got := podcastFailKind(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
}
