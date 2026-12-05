package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

const scFakeID = "FAKEFAKEFAKEFAKEFAKEFAKE00000001"

func scFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/soundcloud/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type scServer struct {
	mu        sync.Mutex
	bundles   int
	batches   []string // ids= of each tracks call
	ids       []string // client_id of each api call
	resolve   func(w http.ResponseWriter, r *http.Request) bool
	batchFail bool
	reject    int // answer 401 to the first N api calls
}

func (s *scServer) loader(t *testing.T) SoundCloud {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case r.URL.Path == "/":
			w.Write(scFile(t, "shell.html"))
		case r.URL.Path == "/assets/0-aaaa.js":
			w.Write(scFile(t, "other.js"))
		case r.URL.Path == "/assets/55-bbbb.js":
			s.bundles++
			w.Write(scFile(t, "bundle.js"))
		case strings.HasPrefix(r.URL.Path, "/api/"):
			s.ids = append(s.ids, r.URL.Query().Get("client_id"))
			if s.reject > 0 {
				s.reject--
				w.WriteHeader(401)
				return
			}
			if s.resolve != nil && s.resolve(w, r) {
				return
			}
			switch r.URL.Path {
			case "/api/resolve":
				switch r.URL.Query().Get("url") {
				case "https://soundcloud.com/flume/sets/skin":
					w.Write(scFile(t, "playlist.json"))
				case "https://soundcloud.com/flume/never-be-like-you":
					w.Write(scFile(t, "track.json"))
				default:
					w.WriteHeader(404)
				}
			case "/api/tracks":
				s.batches = append(s.batches, r.URL.Query().Get("ids"))
				if s.batchFail {
					w.WriteHeader(500)
					return
				}
				var all []map[string]any
				json.Unmarshal(scFile(t, "tracks_batch.json"), &all)
				var out []map[string]any
				for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
					for _, tr := range all {
						if fmt.Sprint(int64(tr["id"].(float64))) == id {
							out = append(out, tr)
						}
					}
				}
				writeJSON(w, out)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	scIDs.Lock()
	scIDs.m = map[string]scID{}
	scIDs.Unlock()
	return SoundCloud{Base: srv.URL + "/api", Web: srv.URL}
}

func scLink(kind links.Kind, id string) links.Link {
	return links.Link{Service: links.SoundCloud, Kind: kind, ID: id}
}

func TestSoundCloudSet(t *testing.T) {
	s := &scServer{}
	sc := s.loader(t)
	r, err := sc.Load(context.Background(), scLink(links.Playlist, "flume/sets/skin"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "SKIN" || r.Artist != "Flume" || r.Truncated {
		t.Fatalf("release = %+v", r)
	}
	// 1 full + 3 stubs of which one was removed from SoundCloud: 4 kept, in set order
	if len(r.Tracks) != 4 {
		t.Fatalf("tracks = %d, want 4", len(r.Tracks))
	}
	if len(s.batches) != 1 || s.batches[0] != "266121791,260217789,999000111,244255359" {
		t.Fatalf("hydration calls = %v, want one batch of the stub ids in set order", s.batches)
	}
	for i, tr := range r.Tracks {
		if tr.TrackNumber != i+1 || tr.Source != "soundcloud" || tr.Title == "" {
			t.Errorf("track %d = %+v", i, tr)
		}
	}
	say := r.Tracks[2]
	if say.Title != "Say It feat. Tove Lo" || say.ISRC != "AUFF01600799" || say.Artist != "Flume" {
		t.Fatalf("track 3 = %+v", say)
	}
	if r.Tracks[0].ISRC != "" || r.Tracks[0].DurationMs <= 0 || !strings.Contains(r.Tracks[0].ArtURL, "-t500x500.") {
		t.Fatalf("track 1 = %+v", r.Tracks[0])
	}
	for _, id := range s.ids {
		if id != scFakeID {
			t.Fatalf("client_id sent = %q", id)
		}
	}
}

func TestSoundCloudPositionCountsKeptTracksOnly(t *testing.T) {
	// the removed stub sits between kept tracks: numbering must have no hole
	s := &scServer{}
	r, err := s.loader(t).Load(context.Background(), scLink(links.Playlist, "flume/sets/skin"))
	if err != nil {
		t.Fatal(err)
	}
	var nums []int
	for _, tr := range r.Tracks {
		nums = append(nums, tr.TrackNumber)
	}
	if fmt.Sprint(nums) != "[1 2 3 4]" {
		t.Fatalf("numbers = %v", nums)
	}
}

func TestSoundCloudHydratesInBatchesOf50(t *testing.T) {
	s := &scServer{}
	s.resolve = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/resolve" {
			return false
		}
		var tr []map[string]any
		for i := 1; i <= 120; i++ {
			tr = append(tr, map[string]any{"id": 500000 + i, "kind": "track"})
		}
		writeJSON(w, map[string]any{"kind": "playlist", "title": "Big", "user": map[string]any{"username": "u"}, "tracks": tr})
		return true
	}
	// none of the fake ids exist in the batch file: all removed, nothing invented
	r, err := s.loader(t).Load(context.Background(), scLink(links.Playlist, "u/sets/big"))
	if err == nil || len(r.Tracks) != 0 {
		t.Fatalf("got %d tracks, %v; want an error for a set with nothing playable", len(r.Tracks), err)
	}
	var sizes []int
	for _, b := range s.batches {
		sizes = append(sizes, len(strings.Split(b, ",")))
	}
	if fmt.Sprint(sizes) != "[50 50 20]" {
		t.Fatalf("batch sizes = %v", sizes)
	}
}

func TestSoundCloudBatchFailureTruncates(t *testing.T) {
	s := &scServer{batchFail: true}
	r, err := s.loader(t).Load(context.Background(), scLink(links.Playlist, "flume/sets/skin"))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated || r.Note == "" || len(r.Tracks) != 1 {
		t.Fatalf("truncated=%v note=%q tracks=%d; want the one full track kept and the cut said aloud", r.Truncated, r.Note, len(r.Tracks))
	}
}

func TestSoundCloudClientIDScrapedOnceAndRefetchedOnRefusal(t *testing.T) {
	s := &scServer{}
	sc := s.loader(t)
	for i := 0; i < 3; i++ {
		if _, err := sc.Load(context.Background(), scLink(links.Track, "flume/never-be-like-you")); err != nil {
			t.Fatal(err)
		}
	}
	if s.bundles != 1 {
		t.Fatalf("bundle fetched %d times, want once (cached)", s.bundles)
	}
	s.reject = 1
	if _, err := sc.Load(context.Background(), scLink(links.Track, "flume/never-be-like-you")); err != nil {
		t.Fatal(err)
	}
	if s.bundles != 2 {
		t.Fatalf("after a 401 the id was fetched %d times in all, want 2", s.bundles)
	}
	s.reject = 5
	if _, err := sc.Load(context.Background(), scLink(links.Track, "flume/never-be-like-you")); err == nil || !strings.Contains(err.Error(), "soundcloud") {
		t.Fatalf("persistent 401 err = %v", err)
	}
	if s.bundles != 3 {
		t.Fatalf("persistent refusal looped: bundles = %d", s.bundles)
	}
}

func TestSoundCloudTrack(t *testing.T) {
	s := &scServer{}
	r, err := s.loader(t).Load(context.Background(), scLink(links.Track, "flume/never-be-like-you"))
	if err != nil || len(r.Tracks) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	tr := r.Tracks[0]
	if tr.Title != "Never Be Like You" || tr.Artist != "Flume, Kai" || tr.ISRC != "AUFF01500784" || tr.Explicit == nil || *tr.Explicit ||
		tr.DurationMs != 233337 || tr.ReleaseDate != "2016-05-27" || tr.Year != 2016 {
		t.Fatalf("track = %+v", tr)
	}
	if _, err := s.loader(t).Load(context.Background(), scLink(links.Track, "nobody/nothing")); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404 err = %v", err)
	}
}

func TestSoundCloudWrongKindAnswer(t *testing.T) {
	s := &scServer{}
	if _, err := s.loader(t).Load(context.Background(), scLink(links.Track, "flume/sets/skin")); err == nil {
		t.Fatal("a set answered for a track link must not load as a track")
	}
}
