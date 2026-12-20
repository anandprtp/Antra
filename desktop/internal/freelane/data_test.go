package freelane

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestIDsQueryAndNulls(t *testing.T) {
	c, fk, _ := activated(t)
	fk.IDsBody = map[string]any{"deezer": "123", "tidal": nil, "asin": "B0ABCDEFGH"}
	got, err := c.IDs(ctx, meta.Track{ISRC: "usum72401994", Title: "Birds & Feather?", Artist: "Billie Eilish", DurationMs: 210000}, false)
	if err != nil || !reflect.DeepEqual(got, IDs{Deezer: "123", ASIN: "B0ABCDEFGH"}) {
		t.Fatalf("got %+v %v", got, err)
	}
	q := fk.LastIDs
	if q["isrc"] != "USUM72401994" || q["title"] != "Birds & Feather?" || q["artist"] != "Billie Eilish" || q["duration_ms"] != "210000" {
		t.Fatalf("query %v", q)
	}
	// long title/artist are cut to 200 bytes on a rune boundary (the fake 400s anything longer)
	long := strings.Repeat("\u00e9", 150) // 300 bytes
	if _, err = c.IDs(ctx, meta.Track{ISRC: "USUM72401994", Title: long, Artist: long}, false); err != nil ||
		len(fk.LastIDs["title"]) != 200 || !utf8.ValidString(fk.LastIDs["artist"]) {
		t.Fatalf("cut: %v %d", err, len(fk.LastIDs["title"]))
	}
}

// QZ-Q1: each source's best master rides along with the ids; nulls and nonsense are dropped (unknown).
func TestIDsQuality(t *testing.T) {
	c, fk, _ := activated(t)
	fk.IDsBody = map[string]any{"tidal": "1", "qobuz": "2", "asin": "B0ABCDEFGH", "quality": map[string]any{
		"tidal":  map[string]any{"bit_depth": 24, "sample_rate": 96000},
		"qobuz":  map[string]any{"bit_depth": 24, "sample_rate": 192000},
		"amazon": nil, "deezer": map[string]any{"bit_depth": 99, "sample_rate": 44100}}}
	got, err := c.IDs(ctx, meta.Track{ISRC: "USUM72401994"}, false)
	want := map[string]Master{"tidal": {24, 96000}, "qobuz": {24, 192000}}
	if err != nil || !reflect.DeepEqual(got.Quality, want) || got.Qobuz != "2" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestQobuzMeta(t *testing.T) {
	c, fk, _ := activated(t)
	fk.QobuzBody = map[string]any{"album/uq8ew5w1qak96": map[string]any{"title": "A"}}
	b, err := c.QobuzMeta(ctx, "album", "uq8ew5w1qak96")
	if err != nil || !strings.Contains(string(b), `"A"`) || fk.Hits["/go/v1/free/qobuz/album/uq8ew5w1qak96"] != 1 {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := c.QobuzMeta(ctx, "album", "missing1"); err == nil || !strings.Contains(err.Error(), "not found on Qobuz") {
		t.Fatalf("404: %v", err)
	}
	for _, bad := range [][2]string{{"album", "a.b"}, {"track", "12a"}, {"artist", "1"}, {"playlist", "x"}} {
		if _, err := c.QobuzMeta(ctx, bad[0], bad[1]); err == nil || !strings.Contains(err.Error(), "bad Qobuz") {
			t.Fatalf("%v: %v", bad, err)
		}
	}
}

func TestIDsNoISRC(t *testing.T) {
	c, fk, _ := activated(t)
	for _, isrc := range []string{"", "short", "USUM7240199!"} {
		before := fk.Hits["/go/v1/free/ids"]
		if _, err := c.IDs(ctx, meta.Track{ISRC: isrc, Title: "x", Artist: "y"}, false); !errors.Is(err, ErrNoISRC) {
			t.Fatalf("%q: %v", isrc, err)
		}
		if fk.Hits["/go/v1/free/ids"] != before {
			t.Fatalf("%q: a request was sent", isrc)
		}
	}
}

// guards the fake against drifting from the real server, which 400s an empty ISRC.
func TestFakeIDsRejectsEmptyISRC(t *testing.T) {
	c, _, _ := activated(t)
	for _, qs := range []string{"isrc=&title=x", "isrc=ABC&title=x", "isrc=USUM72401994&duration_ms=abc",
		"isrc=USUM72401994&duration_ms=3600001", "isrc=USUM72401994&title=" + strings.Repeat("a", 201)} {
		resp, err := c.Do(ctx, "GET", "/go/v1/free/ids?"+qs, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Fatalf("%s: %d", qs, resp.StatusCode)
		}
	}
}

func readAll(t *testing.T, s *Stream) []byte {
	t.Helper()
	defer s.Body.Close()
	b, err := io.ReadAll(s.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestOpenStreamRange(t *testing.T) {
	c, fk, _ := activated(t)
	data := bytes.Repeat([]byte("abcdefghij"), 300)
	fk.Stream("deezer", "42", data, "audio/flac")

	s, err := c.OpenStream(ctx, "deezer", "42", "lossless", 0)
	if err != nil || s.Start != 0 || s.Total != 3000 || s.ContentType != "audio/flac" || s.Status != 200 {
		t.Fatalf("full: %+v %v", s, err)
	}
	if !bytes.Equal(readAll(t, s), data) {
		t.Fatal("body")
	}
	s, err = c.OpenStream(ctx, "deezer", "42", "", 1000)
	if err != nil || s.Start != 1000 || s.Total != 3000 || s.Status != 206 {
		t.Fatalf("ranged: %+v %v", s, err)
	}
	if !bytes.Equal(readAll(t, s), data[1000:]) {
		t.Fatal("ranged body")
	}
	// a server that ignores Range: 200, caller restarts from 0
	fk.IgnoreRange = true
	s, err = c.OpenStream(ctx, "deezer", "42", "", 1000)
	if err != nil || s.Start != 0 || s.Status != 200 || s.Total != 3000 {
		t.Fatalf("ignored: %+v %v", s, err)
	}
	s.Body.Close()
	fk.IgnoreRange = false

	_, err = c.OpenStream(ctx, "deezer", "42", "", 5000)
	var br *BadRangeError
	if !errors.Is(err, ErrBadRange) || !errors.As(err, &br) || br.Size != 3000 {
		t.Fatalf("416: %v", err)
	}
	if _, err = c.OpenStream(ctx, "deezer", "999", "", 0); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("404: %v", err)
	}
	fk.NotFound["deezer"] = true
	if _, err = c.OpenStream(ctx, "deezer", "42", "", 0); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("notfound knob: %v", err)
	}
}

func TestOpenStreamBreak(t *testing.T) {
	c, fk, _ := activated(t)
	fk.Stream("tidal", "7", bytes.Repeat([]byte("z"), 5000), "audio/mp4")
	fk.BreakAfter = 1000
	s, err := c.OpenStream(ctx, "tidal", "7", "hires", 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(s.Body)
	s.Body.Close()
	if err == nil || len(b) != 1000 {
		t.Fatalf("expected a broken body after 1000 bytes, got %d bytes err=%v", len(b), err)
	}
}

func TestLimitsAndBusy(t *testing.T) {
	c, fk, _ := activated(t)
	big := make([]byte, 48<<20) // larger than socket buffers, so an unread body stays open
	fk.Stream("deezer", "1", big, "audio/flac")
	fk.Stream("deezer", "2", []byte("two"), "audio/flac")
	fk.Stream("deezer", "3", []byte("three"), "audio/flac")

	first, err := c.OpenStream(ctx, "deezer", "1", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.OpenStream(ctx, "deezer", "2", "", 0)
	var le *LimitError
	if !errors.As(err, &le) || le.Kind != "rate_limited" {
		t.Fatalf("want rate_limited, got %v", err)
	}
	first.Body.Close()
	deadline := time.Now().Add(5 * time.Second)
	for fk.OpenStreams() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s, err := c.OpenStream(ctx, "deezer", "2", "", 0)
	if err != nil {
		t.Fatalf("after close: %v", err)
	}
	readAll(t, s)
	for fk.OpenStreams() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	// daily limit: counted on 2xx only, once per track (track 2 again is free, 404s never count)
	fk.PerDay = fk.TracksToday
	s, err = c.OpenStream(ctx, "deezer", "2", "", 0)
	if err != nil {
		t.Fatalf("recount: %v", err)
	}
	readAll(t, s)
	for fk.OpenStreams() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = c.OpenStream(ctx, "deezer", "3", "", 0); !errors.As(err, &le) || le.Kind != "daily_limit" {
		t.Fatalf("want daily_limit, got %v", err)
	}
	fk.PerDay = 1 << 20
	before := fk.TracksToday
	c.OpenStream(ctx, "deezer", "555", "", 0)
	if fk.TracksToday != before {
		t.Fatal("a 404 was counted")
	}
}

func TestFakeStreamOrderAndRange(t *testing.T) {
	c, fk, _ := activated(t)
	fk.Stream("deezer", "5", []byte("0123456789"), "audio/flac")
	get := func(path, rng string) (int, string, string) {
		h := http.Header{}
		if rng != "" {
			h.Set("Range", rng)
		}
		resp, err := c.Do(ctx, "GET", path, nil, h)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header.Get("Content-Range")
	}
	if st, b, cr := get("/go/v1/free/stream/deezer/5", "bytes=2-4"); st != 206 || b != "234" || cr != "bytes 2-4/10" {
		t.Fatalf("end honoured: %d %q %q", st, b, cr)
	}
	// validation comes before the lookup: a bad quality is 400 even for an unknown id, an unknown id is 404
	if st, _, _ := get("/go/v1/free/stream/deezer/5?quality=hires", ""); st != 400 {
		t.Fatalf("quality: %d", st)
	}
	if st, _, _ := get("/go/v1/free/stream/deezer/5", "bytes=1-2,5-6"); st != 400 {
		t.Fatalf("range: %d", st)
	}
	if st, _, _ := get("/go/v1/free/stream/deezer/6", ""); st != 404 {
		t.Fatalf("unknown id: %d", st)
	}
}

func TestStreamArgsRefusedBeforeAnyRequest(t *testing.T) {
	c, fk, _ := activated(t)
	hits := len(fk.Hits)
	for _, a := range [][3]string{
		{"soulseek", "1", ""}, {"qobuz", "1", "aac"}, {"qobuz", "B0X", ""}, {"deezer", "1", "hires"}, {"deezer", "../x", ""}, {"deezer", "", ""},
		{"amazon", "123", ""}, {"tidal", "1", "mp3"}, {"deezer", "1a", ""},
	} {
		if _, err := c.OpenStream(ctx, a[0], a[1], a[2], 0); !errors.Is(err, ErrBadPath) {
			t.Fatalf("%v: %v", a, err)
		}
	}
	if _, err := c.OpenStream(ctx, "deezer", "1", "", -1); !errors.Is(err, ErrBadPath) {
		t.Fatal("negative from")
	}
	if len(fk.Hits) != hits {
		t.Fatal("a request was sent")
	}
}

func TestIDsWithApple(t *testing.T) {
	c, fk, _ := activated(t)
	fk.IDsBody = map[string]any{"deezer": "1", "apple": "1739659142"}
	tr := meta.Track{ISRC: "USUM72401994", Title: "x", Artist: "y"}
	got, err := c.IDs(ctx, tr, true)
	if err != nil || got.Apple != "1739659142" || fk.LastIDs["with"] != "apple" {
		t.Fatalf("with: %+v %v %q", got, err, fk.LastIDs["with"])
	}
	got, err = c.IDs(ctx, tr, false)
	if err != nil || got.Apple != "" || fk.LastIDs["with"] != "" {
		t.Fatalf("without: %+v %v %q", got, err, fk.LastIDs["with"])
	}
}

func TestGatewayLyricsClient(t *testing.T) {
	c, fk, _ := activated(t)
	fk.LyricsBody = map[string]any{"lines": []map[string]any{{"t": 5000, "text": "b", "agent": "v2"}, {"t": 1230, "text": "a"}}, "plain": "A\nB"}
	tr := meta.Track{ISRC: "usum72401994", DeezerID: "123", Title: "Birds", Artist: "Billie", Album: "Hit Me", DurationMs: 210000}
	plain, synced, err := c.Lyrics(ctx, tr)
	if err != nil || plain != "A\nB" || synced != "[00:01.23]a\n[00:05.00]b" {
		t.Fatalf("%q %q %v", plain, synced, err)
	}
	q := fk.LastLyrics
	if q["isrc"] != "USUM72401994" || q["deezer_id"] != "123" || q["album"] != "Hit Me" || q["duration_ms"] != "210000" {
		t.Fatalf("query %v", q)
	}
	if fk.Calls["/go/v1/free/lyrics"] != 1 { // the fake only counts correctly signed calls
		t.Fatalf("calls %v", fk.Calls)
	}
	// plain missing -> derived from the lines
	fk.LyricsBody = map[string]any{"lines": []map[string]any{{"t": 1000, "text": "x"}}}
	if plain, _, _ = c.Lyrics(ctx, tr); plain != "x" {
		t.Fatalf("%q", plain)
	}
	// 404 -> empty, no error
	fk.LyricsBody = nil
	if plain, synced, err = c.Lyrics(ctx, tr); err != nil || plain != "" || synced != "" {
		t.Fatalf("404: %q %q %v", plain, synced, err)
	}
	// 500 -> error
	fk.Force["/go/v1/free/lyrics"] = &freelanetest.Forced{Status: 500, Kind: "boom"}
	if _, _, err = c.Lyrics(ctx, tr); err == nil {
		t.Fatal("500 must be an error")
	}
	// no valid ISRC -> empty, no call
	delete(fk.Force, "/go/v1/free/lyrics")
	before := fk.Hits["/go/v1/free/lyrics"]
	if p, s, err := c.Lyrics(ctx, meta.Track{Title: "x"}); err != nil || p != "" || s != "" || fk.Hits["/go/v1/free/lyrics"] != before {
		t.Fatal("a request was sent without an ISRC")
	}
}
