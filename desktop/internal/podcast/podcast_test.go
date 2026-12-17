package podcast

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	ht "net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

// fake serves iTunes lookup/search, one RSS feed, the Spotify token + pathfinder, spclient and a CDN.
type fake struct {
	srv       *ht.Server
	mu        sync.Mutex
	hits      map[string]int
	auth      []string // Authorization header seen by spclient
	cdnAuth   []string // Authorization header seen by the CDN (must stay empty)
	publisher string   // iTunes artistName of the show
	feed      string
	episode   map[string]any // Spotify episodeUnionV2
	audio     []byte
	enclosure string // enclosure URL override
	twins     int    // extra iTunes shows with the same name (other publishers), served at /other<n>.xml
	other     string // RSS of every /other<n>.xml ("" = 404)
}

func (f *fake) hit(p string) { f.mu.Lock(); f.hits[p]++; f.mu.Unlock() }
func (f *fake) count(p string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[p]
}

func newFake(t *testing.T) *fake {
	f := &fake{hits: map[string]int{}, publisher: "Pub Co", audio: mp3Body(t)}
	mux := http.NewServeMux()
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/lookup", func(w http.ResponseWriter, r *http.Request) {
		f.hit("lookup")
		js(w, map[string]any{"results": []any{
			map[string]any{"kind": "podcast", "collectionName": "The Show", "artistName": f.publisher, "feedUrl": f.srv.URL + "/feed.xml", "artworkUrl600": f.srv.URL + "/art.jpg"},
			map[string]any{"kind": "podcast-episode", "trackId": 1000000002, "trackName": "Second Ep", "episodeGuid": "guid-2", "releaseDate": "2026-01-02T08:00:00Z", "episodeUrl": f.srv.URL + "/itunes.mp3"},
		}})
	})
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		f.hit("search")
		res := []any{map[string]any{"collectionName": "the  SHOW", "artistName": f.publisher, "feedUrl": f.srv.URL + "/feed.xml"}}
		for i := 0; i < f.twins; i++ {
			res = append(res, map[string]any{"collectionName": "The Show", "artistName": fmt.Sprintf("Other Pub %d", i), "feedUrl": fmt.Sprintf("%s/other%d.xml", f.srv.URL, i)})
		}
		js(w, map[string]any{"results": res})
	})
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		f.hit("feed")
		io.WriteString(w, f.feedXML())
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/other") || f.other == "" {
			http.NotFound(w, r)
			return
		}
		f.hit("other")
		io.WriteString(w, f.other)
	})
	mux.HandleFunc("/ep1.mp3", func(w http.ResponseWriter, r *http.Request) {
		f.hit("audio")
		f.mu.Lock()
		f.cdnAuth = append(f.cdnAuth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		http.ServeContent(w, r, "ep1.mp3", time.Time{}, bytes.NewReader(f.audio))
	})
	mux.HandleFunc("/cdn.m4a", func(w http.ResponseWriter, r *http.Request) {
		f.hit("cdn")
		f.mu.Lock()
		f.cdnAuth = append(f.cdnAuth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		http.ServeContent(w, r, "cdn.m4a", time.Time{}, bytes.NewReader(f.audio))
	})
	mux.HandleFunc("/art.jpg", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/api/token", func(w http.ResponseWriter, r *http.Request) {
		anon := r.Header.Get("Cookie") == ""
		tok := "usertok"
		if anon {
			tok = "anontok"
		}
		js(w, map[string]any{"accessToken": tok, "isAnonymous": anon, "clientId": "cid", "accessTokenExpirationTimestampMs": time.Now().Add(time.Hour).UnixMilli()})
	})
	mux.HandleFunc("/pathfinder/v2/query", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Op string `json:"operationName"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		f.hit("q:" + b.Op)
		switch b.Op {
		case "getEpisodeOrChapter":
			js(w, map[string]any{"data": map[string]any{"episodeUnionV2": f.episode}})
		case "queryPodcastEpisodes":
			ep := f.episode
			js(w, map[string]any{"data": map[string]any{"podcastUnionV2": map[string]any{"__typename": "Podcast", "name": "The Show",
				"publisher": map[string]any{"name": "Pub Co"},
				"episodesV2": map[string]any{"totalCount": 2, "items": []any{
					map[string]any{"entity": map[string]any{"data": ep}},
					map[string]any{"entity": map[string]any{"data": spEpisode("Only On Spotify", "2026-03-03", "zzzzzzzzzzzzzzzzzzzzzz")}},
				}}}}})
		default:
			http.Error(w, "no", 400)
		}
	})
	mux.HandleFunc("/track-playback/v1/media/", func(w http.ResponseWriter, r *http.Request) {
		f.hit("playback")
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		uri := strings.TrimPrefix(r.URL.Path, "/track-playback/v1/media/")
		js(w, map[string]any{"media": map[string]any{uri: map[string]any{"item": map[string]any{"manifest": map[string]any{"file_ids_mp4": []any{
			map[string]any{"file_id": "low", "format": 10, "average_bitrate": 96000},
			map[string]any{"file_id": "high", "format": 11, "average_bitrate": 128000},
		}}}}}})
	})
	mux.HandleFunc("/storage-resolve/v2/files/audio/interactive/", func(w http.ResponseWriter, r *http.Request) {
		f.hit("resolve:" + strings.TrimPrefix(r.URL.Path, "/storage-resolve/v2/files/audio/interactive/"))
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		js(w, map[string]any{"cdnurl": []string{f.srv.URL + "/cdn.m4a"}})
	})
	f.srv = ht.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	f.episode = spEpisode("First Ep", "2026-01-02", "aaaaaaaaaaaaaaaaaaaaaa")
	return f
}

func spEpisode(title, date, id string) map[string]any {
	return map[string]any{"__typename": "Episode", "name": title, "uri": "spotify:episode:" + id,
		"duration": map[string]any{"totalMilliseconds": 600000}, "releaseDate": map[string]any{"isoString": date + "T10:00:00Z"},
		"podcastV2": map[string]any{"data": map[string]any{"name": "The Show", "publisher": map[string]any{"name": "Pub Co"}}}}
}

func (f *fake) feedXML() string {
	if f.feed != "" {
		return f.feed
	}
	enc := f.enclosure
	if enc == "" {
		enc = f.srv.URL + "/ep1.mp3"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel><title>The Show</title><itunes:author>Pub Co</itunes:author>
<item><title>First  ep</title><guid>guid-1</guid><pubDate>Fri, 02 Jan 2026 09:00:00 +0000</pubDate><enclosure url="` + enc + `" type="audio/mpeg"/><itunes:duration>10:00</itunes:duration></item>
<item><title>Second Ep</title><guid>https://x.example/ep/1000000002</guid><pubDate>Sat, 03 Jan 2026 09:00:00 +0000</pubDate><enclosure url="` + enc + `" type="audio/mpeg"/></item>
</channel></rss>`
}

func (f *fake) deps(user bool) Deps {
	d := Deps{Spotify: &meta.Spotify{HTTP: f.srv.Client(), Web: f.srv.URL, API: f.srv.URL}, HTTP: f.srv.Client(), Media: f.srv.Client(),
		Check: func(string) error { return nil }, ITunes: f.srv.URL, SPClient: f.srv.URL}
	if user {
		d.User = &meta.Spotify{HTTP: f.srv.Client(), Web: f.srv.URL, API: f.srv.URL, SpDC: "fake-spdc-value"}
	}
	return d
}

func mp3Body(t *testing.T) []byte {
	b, err := os.ReadFile("../tag/testdata/t.mp3")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAppleEpisodeFromFeed(t *testing.T) {
	f := newFake(t)
	l, _ := links.Parse("https://podcasts.apple.com/us/podcast/the-show/id123?i=1000000002")
	r, err := Load(context.Background(), l, f.deps(false))
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != "podcast" || len(r.Tracks) != 1 {
		t.Fatalf("%+v", r)
	}
	tr := r.Tracks[0]
	if tr.Title != "Second Ep" || tr.Podcast == nil || tr.Podcast.GUID != "https://x.example/ep/1000000002" || tr.Podcast.AudioURL != f.srv.URL+"/ep1.mp3" || tr.RowID == "" {
		t.Fatalf("episode by id-in-guid: %+v %+v", tr, tr.Podcast)
	}
	if tr.Album != "The Show" || tr.Artist != "Pub Co" || tr.ReleaseDate != "2026-01-03" {
		t.Fatalf("fields: %+v", tr)
	}
	// Show link: every feed item, newest first.
	l, _ = links.Parse("https://podcasts.apple.com/us/podcast/the-show/id123")
	r, err = Load(context.Background(), l, f.deps(false))
	if err != nil || len(r.Tracks) != 2 || r.Tracks[0].Title != "Second Ep" || r.Tracks[1].Title != "First  ep" || r.Tracks[0].RowID == r.Tracks[1].RowID {
		t.Fatalf("show: %v %+v", err, r.Tracks)
	}
}

func TestSpotifyEpisodeMatchedInRSS(t *testing.T) {
	f := newFake(t)
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	r, err := Load(context.Background(), l, f.deps(false))
	if err != nil {
		t.Fatal(err)
	}
	if p := r.Tracks[0].Podcast; p.AudioURL != f.srv.URL+"/ep1.mp3" || p.GUID != "guid-1" {
		t.Fatalf("not matched in RSS: %+v", p)
	}
	if f.count("q:getEpisodeOrChapter") != 1 || f.count("search") != 1 {
		t.Fatalf("hits %v", f.hits)
	}
}

func TestSpotifyEpisodeTwoDaysOffNotMatched(t *testing.T) {
	f := newFake(t)
	f.episode = spEpisode("First Ep", "2026-01-05", "aaaaaaaaaaaaaaaaaaaaaa") // RSS has Jan 2
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	if _, err := Load(context.Background(), l, f.deps(false)); !errors.Is(err, ErrNeedsSpotify) {
		t.Fatalf("got %v", err)
	}
	r, err := Load(context.Background(), l, f.deps(true))
	if err != nil || r.Tracks[0].Podcast.AudioURL != "" || r.Tracks[0].Podcast.SpotifyID != "aaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("Spotify path not chosen: %v %+v", err, r)
	}
}

func TestSpotifyPublisherMismatchNotUsed(t *testing.T) {
	f := newFake(t)
	f.publisher = "Someone Else"
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	if _, err := Load(context.Background(), l, f.deps(false)); !errors.Is(err, ErrNeedsSpotify) {
		t.Fatalf("got %v", err)
	}
	if f.count("feed") != 0 {
		t.Fatal("a feed of another publisher was read")
	}
}

// noPublisher is what anonymous Spotify answers: the show carries no publisher (ruling T7-A).
func noPublisher(ep map[string]any) map[string]any {
	ep["podcastV2"] = map[string]any{"data": map[string]any{"name": "The Show"}}
	return ep
}

func TestNoPublisherExactNameAndEpisodeMatchUsesRSS(t *testing.T) {
	f := newFake(t)
	f.publisher = "Whoever"
	f.episode = noPublisher(f.episode)
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	r, err := Load(context.Background(), l, f.deps(false))
	if err != nil || r.Tracks[0].Podcast.AudioURL != f.srv.URL+"/ep1.mp3" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestNoPublisherDateOffNotUsed(t *testing.T) {
	f := newFake(t)
	f.episode = noPublisher(spEpisode("First Ep", "2026-01-04", "aaaaaaaaaaaaaaaaaaaaaa"))
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	if _, err := Load(context.Background(), l, f.deps(false)); !errors.Is(err, ErrNeedsSpotify) {
		t.Fatalf("got %v", err)
	}
}

// emptyFeed is a valid feed without the episode.
const emptyFeed = `<rss><channel><item><title>Something Else</title><guid>x</guid><pubDate>Fri, 02 Jan 2026 09:00:00 +0000</pubDate><enclosure url="https://cdn.example.com/x.mp3"/></item></channel></rss>`

func TestNoPublisherEpisodeOnlyInSecondFeed(t *testing.T) {
	f := newFake(t)
	f.twins = 1
	f.other = f.feedXML() // the episode lives in the second show's feed only
	f.feed = emptyFeed
	f.episode = noPublisher(f.episode)
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	r, err := Load(context.Background(), l, f.deps(false))
	if err != nil || r.Tracks[0].Podcast.GUID != "guid-1" || f.count("other") != 1 {
		t.Fatalf("%v %+v hits %v", err, r, f.hits)
	}
}

func TestNoPublisherEpisodeInBothFeedsRefused(t *testing.T) {
	f := newFake(t)
	f.twins = 1
	f.other = f.feedXML()
	f.episode = noPublisher(f.episode)
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	if _, err := Load(context.Background(), l, f.deps(false)); !errors.Is(err, ErrNeedsSpotify) {
		t.Fatalf("got %v", err)
	}
	// A known publisher still picks the right one of the two.
	f.episode = spEpisode("First Ep", "2026-01-02", "aaaaaaaaaaaaaaaaaaaaaa")
	if r, err := Load(context.Background(), l, f.deps(false)); err != nil || r.Tracks[0].Podcast.AudioURL == "" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestNoPublisherFourSameNamedShowsNotLoaded(t *testing.T) {
	f := newFake(t)
	f.twins = 3
	f.other = f.feedXML()
	f.episode = noPublisher(f.episode)
	l, _ := links.Parse("https://open.spotify.com/episode/aaaaaaaaaaaaaaaaaaaaaa")
	if _, err := Load(context.Background(), l, f.deps(false)); !errors.Is(err, ErrNeedsSpotify) {
		t.Fatalf("got %v", err)
	}
	if f.count("feed")+f.count("other") != 0 {
		t.Fatalf("feeds loaded: %v", f.hits)
	}
}

func TestSpotifyShowWithoutUserKeepsMatched(t *testing.T) {
	f := newFake(t)
	l, _ := links.Parse("https://open.spotify.com/show/bbbbbbbbbbbbbbbbbbbbbb")
	r, err := Load(context.Background(), l, f.deps(false))
	if err != nil || len(r.Tracks) != 1 || !r.Truncated || !strings.Contains(r.Note, "Spotify") {
		t.Fatalf("%v %+v", err, r)
	}
	r, err = Load(context.Background(), l, f.deps(true))
	if err != nil || len(r.Tracks) != 2 || r.Tracks[1].Podcast.SpotifyID != "zzzzzzzzzzzzzzzzzzzzzz" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestDownloadRSSWritesAndTags(t *testing.T) {
	f := newFake(t)
	l, _ := links.Parse("https://podcasts.apple.com/us/podcast/the-show/id123?i=1000000002")
	d := f.deps(false)
	r, err := Load(context.Background(), l, d)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	p, err := Download(context.Background(), "", r.Tracks[0], root, naming.Defaults(), d)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "Podcasts", "The Show", "2026-01-03 - Second Ep.mp3")
	if p != want {
		t.Fatalf("path %s want %s", p, want)
	}
	if _, err := os.Stat(p + ".part"); !os.IsNotExist(err) {
		t.Fatal(".part left behind")
	}
	tg, err := tag.Read(p)
	if err != nil || tg.Title != "Second Ep" || tg.Album != "The Show" || len(tg.Artists) != 1 || tg.Artists[0] != "Pub Co" || !strings.HasPrefix(tg.Date, "2026-01-03") {
		t.Fatalf("tags %v %+v", err, tg)
	}
	n := f.count("audio")
	if _, err := Download(context.Background(), "", r.Tracks[0], root, naming.Defaults(), d); !errors.Is(err, ErrExists) {
		t.Fatalf("existing file: %v", err)
	}
	if f.count("audio") != n {
		t.Fatal("existing file downloaded again")
	}
}

func TestSpotifyPathOnlyWithUser(t *testing.T) {
	f := newFake(t)
	tr := meta.Track{Title: "X", Album: "The Show", Artist: "Pub Co", ReleaseDate: "2026-01-02", RowID: "r",
		Podcast: &meta.Episode{ShowName: "The Show", Publisher: "Pub Co", SpotifyID: "aaaaaaaaaaaaaaaaaaaaaa"}}
	if _, err := Download(context.Background(), "", tr, t.TempDir(), naming.Defaults(), f.deps(false)); !errors.Is(err, ErrNeedsSpotify) {
		t.Fatalf("got %v", err)
	}
	if f.count("playback") != 0 {
		t.Fatal("spclient called without a user")
	}
	f.audio = m4aBody(t, false)
	p, err := Download(context.Background(), "", tr, t.TempDir(), naming.Defaults(), f.deps(true))
	if err != nil || filepath.Ext(p) != ".m4a" {
		t.Fatalf("%v %s", err, p)
	}
	if f.count("resolve:11/high") != 1 {
		t.Fatalf("highest bitrate not chosen: %v", f.hits)
	}
	for _, a := range f.auth {
		if a != "Bearer usertok" {
			t.Fatalf("spclient auth %q", a)
		}
	}
	for _, a := range f.cdnAuth {
		if a != "" {
			t.Fatal("credential sent to the CDN")
		}
	}
}

func TestUserClientRefusesOtherHosts(t *testing.T) {
	d := Deps{User: &meta.Spotify{SpDC: "fake"}}
	req, _ := http.NewRequest("GET", "https://example.com/x", nil)
	if _, err := d.userClient().Do(req); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("got %v", err)
	}
}

func TestEnclosureOnPrivateAddressRefused(t *testing.T) {
	f := newFake(t)
	d := f.deps(false)
	d.Check = nil // the real direct media guard
	tr := meta.Track{Title: "X", ReleaseDate: "2026-01-02", Podcast: &meta.Episode{ShowName: "S", AudioURL: "https://10.0.0.5/a.mp3"}}
	if _, err := Download(context.Background(), "", tr, t.TempDir(), naming.Defaults(), d); err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("got %v", err)
	}
}

func TestDecryptOnlyForEncryptedMP4(t *testing.T) {
	f := newFake(t)
	calls := 0
	old := decrypt
	defer func() { decrypt = old }()
	decrypt = func(ctx context.Context, ff, in, out string) error {
		calls++
		b, _ := os.ReadFile(in)
		return os.WriteFile(out, bytes.ReplaceAll(b, []byte("enca"), []byte("mp4a")), 0o600)
	}
	tr := meta.Track{Title: "X", ReleaseDate: "2026-01-02", Podcast: &meta.Episode{ShowName: "S", AudioURL: f.srv.URL + "/ep1.mp3"}}
	for i, enc := range []bool{false, true} {
		f.audio = m4aBody(t, enc)
		p, err := Download(context.Background(), "ffmpeg", tr, t.TempDir(), naming.Defaults(), f.deps(false))
		if err != nil || filepath.Ext(p) != ".m4a" { // the sniffed MP4 body names the file
			t.Fatalf("%d: %v %s", i, err, p)
		}
		if want := map[bool]int{false: 0, true: 1}[enc]; calls != want {
			t.Fatalf("encrypted=%v: decrypt ran %d times", enc, calls)
		}
	}
	f.audio = m4aBody(t, true)
	if _, err := Download(context.Background(), "", tr, t.TempDir(), naming.Defaults(), f.deps(false)); err == nil {
		t.Fatal("encrypted MP4 without FFmpeg must fail")
	}
}

// m4aBody is the AAC fixture; encrypted swaps its sample entry for "enca".
func m4aBody(t *testing.T, encrypted bool) []byte {
	b, err := os.ReadFile("../tag/testdata/t_aac.m4a")
	if err != nil {
		t.Fatal(err)
	}
	if encrypted {
		i := bytes.Index(b, []byte("mp4a"))
		if i < 0 {
			t.Fatal("fixture has no mp4a entry")
		}
		b = append([]byte(nil), b...)
		copy(b[i:], "enca")
	}
	return b
}

func TestFold(t *testing.T) {
	if fold("  The  SHOW ") != "the show" || !sameDay("2026-01-02", "2026-01-03") || sameDay("2026-01-02", "2026-01-04") {
		t.Fatal("fold/sameDay")
	}
}

// TestLiveApplePodcast loads a public Apple Podcasts show (no credential).
func TestLiveApplePodcast(t *testing.T) {
	if os.Getenv("ANTRA_LIVE") != "1" {
		t.Skip("set ANTRA_LIVE=1")
	}
	l, _ := links.Parse("https://podcasts.apple.com/us/podcast/the-daily/id1200361736")
	r, err := Load(context.Background(), l, Deps{Spotify: &meta.Spotify{}})
	if err != nil || len(r.Tracks) == 0 || r.Tracks[0].Podcast.AudioURL == "" {
		t.Fatalf("%v %d", err, len(r.Tracks))
	}
	t.Logf("%s: %d episodes, newest %q", r.Title, len(r.Tracks), r.Tracks[0].Title)
	l, _ = links.Parse("https://open.spotify.com/show/3IM0lmZxpFAY7CwMuv9H4g") // The Daily on Spotify
	r, err = Load(context.Background(), l, Deps{Spotify: &meta.Spotify{}})
	t.Logf("anonymous Spotify show: err=%v episodes=%d note=%q", err, len(r.Tracks), r.Note)
	var v struct {
		EpisodeUnionV2 spEp `json:"episodeUnionV2"`
	}
	d := Deps{Spotify: &meta.Spotify{}}
	err = d.query(context.Background(), "getEpisodeOrChapter", map[string]any{"uri": "spotify:episode:76znOJr6u4B05it7NiZXxd"}, &v)
	t.Logf("anonymous getEpisodeOrChapter: err=%v type=%q show=%q publisher=%q", err, v.EpisodeUnionV2.Typename,
		v.EpisodeUnionV2.PodcastV2.Data.Name, v.EpisodeUnionV2.PodcastV2.Data.Publisher.Name)
}

// TestDefaultMediaClientRefusesPrivateRedirect: an enclosure that redirects to a private host is refused per hop.
func TestDefaultMediaClientRefusesPrivateRedirect(t *testing.T) {
	c := Deps{}.media()
	for _, u := range []string{"https://10.0.0.5/a.mp3", "https://127.0.0.1/a.mp3", "http://cdn.example.com/a.mp3"} {
		req, _ := http.NewRequest("GET", u, nil)
		if c.CheckRedirect == nil || c.CheckRedirect(req, nil) == nil {
			t.Errorf("redirect to %s not refused", u)
		}
	}
	ok, _ := http.NewRequest("GET", "https://cdn.example.com/a.mp3", nil)
	if err := c.CheckRedirect(ok, nil); err != nil {
		t.Errorf("public redirect refused: %v", err)
	}
}
