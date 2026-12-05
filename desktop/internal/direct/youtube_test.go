package direct

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

type ytFake struct {
	srv                  *httptest.Server
	mu                   sync.Mutex
	visitors             []string // visitor id per player call (body)
	headers              []string // X-Goog-Visitor-Id per player call
	loginRequired        int      // first N player calls answer LOGIN_REQUIRED
	swCalls              int
	ranges               []string
	media                []byte // body of every media itag
	ignoreRange          bool   // answer 200 + the whole body to ranges at pos>0
	shortBy              int    // bytes the media server withholds in total
	searchBody           map[string]any
	playerFor, searchFor string
}

func newYT(t *testing.T) *ytFake {
	t.Helper()
	f := &ytFake{media: bytes.Repeat([]byte("0123456789abcdef"), 1<<20/16*9)} // 9 MiB
	mux := http.NewServeMux()
	mux.HandleFunc("/sw.js_data", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.swCalls++
		n := f.swCalls
		f.mu.Unlock()
		b, _ := os.ReadFile("testdata/yt_swjs_data.txt")
		w.Write(bytes.Replace(b, []byte("CgtDdVZvRDh5"), []byte("CgtFRESH"+strconv.Itoa(n)+"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"), 1))
	})
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&f.searchBody)
		b, _ := os.ReadFile("testdata/yt_search.json")
		w.Write(b)
	})
	mux.HandleFunc("/player", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		cl := body["context"].(map[string]any)["client"].(map[string]any)
		f.mu.Lock()
		f.visitors = append(f.visitors, cl["visitorData"].(string))
		f.headers = append(f.headers, r.Header.Get("X-Goog-Visitor-Id"))
		f.playerFor = body["videoId"].(string)
		deny := f.loginRequired > 0
		if deny {
			f.loginRequired--
		}
		f.mu.Unlock()
		if cl["clientName"] != "VISIONOS" {
			t.Errorf("client %v", cl["clientName"])
		}
		if deny {
			w.Write([]byte(`{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"Sign in"}}`))
			return
		}
		b, _ := os.ReadFile("testdata/yt_player.json")
		w.Write(bytes.ReplaceAll(b, []byte("@MEDIA@"), []byte(f.srv.URL+"/media")))
	})
	mux.HandleFunc("/media/", func(w http.ResponseWriter, r *http.Request) {
		rg := r.Header.Get("Range")
		f.mu.Lock()
		f.ranges = append(f.ranges, rg)
		f.mu.Unlock()
		var a, b int
		if _, err := fmtSscan(rg, &a, &b); err != nil || b >= len(f.media) {
			b = len(f.media) - 1
		}
		if f.ignoreRange && a > 0 {
			w.WriteHeader(200)
			w.Write(f.media)
			return
		}
		end := b + 1
		if f.shortBy > 0 {
			end = max(a, end-f.shortBy)
		}
		w.Header().Set("Content-Range", "bytes "+strconv.Itoa(a)+"-"+strconv.Itoa(b)+"/"+strconv.Itoa(len(f.media)))
		w.WriteHeader(206)
		w.Write(f.media[a:end])
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func fmtSscan(rg string, a, b *int) (int, error) {
	rg = strings.TrimPrefix(rg, "bytes=")
	p := strings.SplitN(rg, "-", 2)
	var err error
	if *a, err = strconv.Atoi(p[0]); err != nil {
		return 0, err
	}
	if len(p) < 2 {
		return 1, io.EOF
	}
	*b, err = strconv.Atoi(p[1])
	return 2, err
}

func (f *ytFake) yt(t *testing.T) *YouTube {
	t.Helper()
	y := NewYouTube()
	y.SearchURL, y.PlayerURL, y.VisitorURL = f.srv.URL+"/search", f.srv.URL+"/player", f.srv.URL+"/sw.js_data"
	return y
}

func TestSearchMapsResults(t *testing.T) {
	f := newYT(t)
	rs, err := f.yt(t).Search(context.Background(), meta.Track{Title: "Mr. Brightside", Artist: "The Killers", Artists: []string{"The Killers"}}, format.MP3)
	if err != nil || len(rs) != 4 {
		t.Fatalf("%d %v", len(rs), err)
	}
	r := rs[0]
	if r.Source != "youtube" || r.ID != "m2zUrruKjDQ" || r.Title != "Mr. Brightside" || r.DurationMs != 223000 ||
		len(r.Artists) != 1 || r.Artists[0] != "The Killers" || r.Extra["fmt"] != "mp3" {
		t.Fatalf("%+v", r)
	}
	// "Todd Barriage & Cat Damage": both artists, the album is not one
	if got := rs[3].Artists; len(got) != 2 || got[1] != "Cat Damage" {
		t.Fatalf("%v", got)
	}
	if f.searchBody["params"] != songsParams || f.searchBody["query"] != "Mr. Brightside The Killers" {
		t.Fatalf("%v", f.searchBody)
	}
	if f.searchBody["context"].(map[string]any)["client"].(map[string]any)["clientName"] != "WEB_REMIX" {
		t.Fatal("client")
	}
}

func TestSearchRefusesLosslessFormats(t *testing.T) {
	f := newYT(t)
	for _, ff := range []format.Format{format.FLAC, format.FLAC24, format.FLAC16, format.ALAC, format.AAC} {
		rs, err := f.yt(t).Search(context.Background(), meta.Track{Title: "x"}, ff)
		if err == nil || rs != nil {
			t.Fatalf("%s: %v %v", ff, rs, err)
		}
	}
	if f.searchBody != nil {
		t.Fatal("a refused format must not even search")
	}
}

func TestPlayerSendsVisitorIDTwice(t *testing.T) {
	f := newYT(t)
	y := f.yt(t)
	st, err := y.Open(context.Background(), Result{ID: "vid", Extra: map[string]string{"fmt": "opus"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Body.Close()
	if len(f.visitors) != 1 || f.visitors[0] == "" || f.visitors[0] != f.headers[0] || !strings.HasPrefix(f.visitors[0], "CgtFRESH1") {
		t.Fatalf("%v %v", f.visitors, f.headers)
	}
	// the id is cached: a second video does not hit sw.js_data again
	if st2, err := y.Open(context.Background(), Result{ID: "vid2", Extra: map[string]string{"fmt": "opus"}}, 0); err == nil {
		defer st2.Body.Close()
	}
	if f.swCalls != 1 {
		t.Fatalf("sw calls %d", f.swCalls)
	}
}

func TestLoginRequiredRetriesOnceWithFreshID(t *testing.T) {
	f := newYT(t)
	f.loginRequired = 1
	y := f.yt(t)
	if err := openClose(y, context.Background(), Result{ID: "v", Extra: map[string]string{"fmt": "opus"}}, 0); err != nil {
		t.Fatal(err)
	}
	if len(f.visitors) != 2 || f.visitors[0] == f.visitors[1] || f.swCalls != 2 {
		t.Fatalf("%v sw=%d", f.visitors, f.swCalls)
	}
	f2 := newYT(t)
	f2.loginRequired = 5
	if _, err := f2.yt(t).Open(context.Background(), Result{ID: "v", Extra: map[string]string{"fmt": "opus"}}, 0); err == nil {
		t.Fatal("two refusals must be an error")
	}
	if len(f2.visitors) != 2 {
		t.Fatalf("exactly one retry, got %d calls", len(f2.visitors))
	}
}

func TestItagPreference(t *testing.T) {
	f := newYT(t)
	y := f.yt(t)
	ctx := context.Background()
	if err := openClose(y, ctx, Result{ID: "a", Extra: map[string]string{"fmt": "opus"}}, 0); err != nil {
		t.Fatal(err)
	}
	if err := openClose(y, ctx, Result{ID: "b", Extra: map[string]string{"fmt": "mp3"}}, 0); err != nil {
		t.Fatal(err)
	}
	if a, b := y.info["a|opus"], y.info["b|mp3"]; a.itag != 251 || a.kbps != 147 || b.itag != 140 || b.kbps != 132 {
		t.Fatalf("%+v %+v", a, b)
	}
	// no itag 140 -> mp3 falls back to 251
	m, err := os.ReadFile("testdata/yt_player.json")
	if err != nil {
		t.Fatal(err)
	}
	only251 := bytes.Replace(m, []byte(`"itag":140`), []byte(`"itag":18`), 1)
	var cur = only251
	mux := http.NewServeMux()
	mux.HandleFunc("/player", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.ReplaceAll(cur, []byte("@MEDIA@"), []byte(f.srv.URL+"/media")))
	})
	s2 := httptest.NewServer(mux)
	defer s2.Close()
	y2 := f.yt(t)
	y2.PlayerURL = s2.URL + "/player"
	if err := openClose(y2, ctx, Result{ID: "c", Extra: map[string]string{"fmt": "mp3"}}, 0); err != nil || y2.info["c|mp3"].itag != 251 {
		t.Fatalf("%d %v", y2.info["c|mp3"].itag, err)
	}
}

func TestOpenRangesFromOffset(t *testing.T) {
	f := newYT(t)
	y := f.yt(t)
	from := int64(2 << 20)
	st, err := y.Open(context.Background(), Result{ID: "v", Extra: map[string]string{"fmt": "opus"}}, from)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Body.Close()
	if st.Start != from || st.Total != 3531179 {
		t.Fatalf("start %d total %d", st.Start, st.Total)
	}
	if len(f.ranges) != 1 || f.ranges[0] != "bytes=2097152-3531178" {
		t.Fatalf("%v", f.ranges)
	}
}

func TestOpenReadsInFourMiBRanges(t *testing.T) {
	f := newYT(t)
	// the fake claims a 9 MiB file by rewriting contentLength in the fixture
	b, _ := os.ReadFile("testdata/yt_player.json")
	big := bytes.Replace(b, []byte(`"3531179"`), []byte(`"`+strconv.Itoa(len(f.media))+`"`), 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/player", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.ReplaceAll(big, []byte("@MEDIA@"), []byte(f.srv.URL+"/media")))
	})
	s2 := httptest.NewServer(mux)
	defer s2.Close()
	y := f.yt(t)
	y.PlayerURL = s2.URL + "/player"
	st, err := y.Open(context.Background(), Result{ID: "v", Extra: map[string]string{"fmt": "opus"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(st.Body)
	if err != nil || !bytes.Equal(got, f.media) {
		t.Fatalf("%d bytes, %v", len(got), err)
	}
	want := []string{"bytes=0-4194303", "bytes=4194304-8388607", "bytes=8388608-" + strconv.Itoa(len(f.media)-1)}
	if strings.Join(f.ranges, ",") != strings.Join(want, ",") {
		t.Fatalf("%v", f.ranges)
	}
}

func TestShortBodyCaughtByFetch(t *testing.T) {
	f := newYT(t)
	b, _ := os.ReadFile("testdata/yt_player.json")
	small := bytes.Replace(b, []byte(`"3531179"`), []byte(`"3000000"`), 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/player", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.ReplaceAll(small, []byte("@MEDIA@"), []byte(f.srv.URL+"/media")))
	})
	s2 := httptest.NewServer(mux)
	defer s2.Close()
	y := f.yt(t)
	y.PlayerURL = s2.URL + "/player"
	f.shortBy = 1000 // every range answer is 1000 bytes short
	part := t.TempDir() + "/t.part"
	_, err := download.Fetch(context.Background(), func(ctx context.Context, from int64) (*freelane.Stream, error) {
		return y.Open(ctx, Result{ID: "v", Extra: map[string]string{"fmt": "opus"}}, from)
	}, part, func(media.Kind) bool { return true }, nil)
	if err == nil {
		t.Fatal("a short body must not be accepted")
	}
}

func openClose(y *YouTube, ctx context.Context, r Result, from int64) error {
	st, err := y.Open(ctx, r, from)
	if err == nil {
		st.Body.Close()
	}
	return err
}

func TestOpenRefusesOtherFormats(t *testing.T) {
	f := newYT(t)
	y := f.yt(t)
	for _, ex := range []map[string]string{nil, {}, {"fmt": "flac"}, {"fmt": "aac"}} {
		if _, err := y.Open(context.Background(), Result{ID: "v", Extra: ex}, 0); err == nil {
			t.Fatalf("%v accepted", ex)
		}
	}
	if len(f.visitors) != 0 {
		t.Fatal("refused before any player call")
	}
}

func TestRangeAnsweredWithWholeFileIsAnError(t *testing.T) {
	f := newYT(t)
	f.ignoreRange = true
	b, _ := os.ReadFile("testdata/yt_player.json")
	big := bytes.Replace(b, []byte(`"3531179"`), []byte(`"`+strconv.Itoa(len(f.media))+`"`), 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/player", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.ReplaceAll(big, []byte("@MEDIA@"), []byte(f.srv.URL+"/media")))
	})
	s2 := httptest.NewServer(mux)
	defer s2.Close()
	y := f.yt(t)
	y.PlayerURL = s2.URL + "/player"
	st, err := y.Open(context.Background(), Result{ID: "v", Extra: map[string]string{"fmt": "opus"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Body.Close()
	got, err := io.ReadAll(st.Body)
	if err == nil || len(got) > 4<<20 {
		t.Fatalf("%d bytes, err %v: the whole-file answer must not be appended", len(got), err)
	}
}

func TestIdentityNamesItagAndLength(t *testing.T) {
	f := newYT(t)
	y := f.yt(t)
	op, err := y.Identity(context.Background(), Result{ID: "vid", Extra: map[string]string{"fmt": "opus"}})
	mp, err2 := y.Identity(context.Background(), Result{ID: "vid", Extra: map[string]string{"fmt": "mp3"}})
	if err != nil || err2 != nil || !strings.HasPrefix(op, "itag251:") || !strings.HasPrefix(mp, "itag140:") {
		t.Fatalf("%q %v %q %v", op, err, mp, err2)
	}
}
