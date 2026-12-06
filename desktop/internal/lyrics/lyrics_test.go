package lyrics

import (
	"context"
	js "encoding/json"
	"errors"
	"net/http"
	htest "net/http/httptest"
	"os"
	fp "path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

var bg = context.Background()

const goodLRC = "[00:01.00]one\n[00:05.00]two\n[00:09.00]three\n[00:12.00]four"

var track = meta.Track{Title: "Birds", Artist: "Billie", Album: "Hit Me", ISRC: "usum72401994", DurationMs: 210000}

// rig is one httptest server answering every provider by path.
type rig struct {
	*htest.Server
	mu   sync.Mutex
	hits map[string]int
	h    map[string]http.HandlerFunc
}

func newRig(t *testing.T) *rig {
	r := &rig{hits: map[string]int{}, h: map[string]http.HandlerFunc{}}
	r.Server = htest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.mu.Lock()
		r.hits[q.URL.Path]++
		f := r.h[q.URL.Path]
		if f == nil && strings.HasPrefix(q.URL.Path, "/s/") {
			f = r.h["/s/"]
		}
		r.mu.Unlock()
		if f == nil {
			http.NotFound(w, q)
			return
		}
		f(w, q)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *rig) count(p string) int { r.mu.Lock(); defer r.mu.Unlock(); return r.hits[p] }

func (r *rig) fetcher(cache *Cache) *Fetcher {
	return &Fetcher{Cache: cache, LRCLIB: r.URL, LRCRed: r.URL, LyricsPlus: []string{r.URL}, Boidu: r.URL, Timeout: 200 * time.Millisecond}
}

func jsonBody(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { js.NewEncoder(w).Encode(v) }
}

func hang(w http.ResponseWriter, q *http.Request) { <-q.Context().Done() }

func TestChainOrderAndSyncedWins(t *testing.T) {
	r := newRig(t)
	r.h["/api/get"] = jsonBody(map[string]string{"plainLyrics": "plain from lrclib", "syncedLyrics": ""})
	data, _ := os.ReadFile("testdata/lrcred.lrc")
	r.h["/s/"] = func(w http.ResponseWriter, _ *http.Request) { w.Write(data) }
	got := r.fetcher(nil).Fetch(bg, track)
	if got.Provider != "lrcred" || !strings.HasPrefix(got.Synced, "[00:01.00]Hello there") || strings.Contains(got.Synced, "<") {
		t.Fatalf("%+v", got)
	}
	if got.Plain != "Hello there\nsecond line\nthird line\nfourth" {
		t.Fatalf("plain %q", got.Plain)
	}
	// every LRCLIB shape ran before lrc.red, the later providers did not
	if r.count("/api/get") != 2 || r.count("/api/search") < 1 || r.count("/v2/lyrics/get") != 0 || r.count("/getLyrics") != 0 {
		t.Fatalf("hits %v", r.hits)
	}
}

func TestPlainFallbackKeptWhenNoSynced(t *testing.T) {
	r := newRig(t)
	r.h["/api/get"] = jsonBody(map[string]string{"plainLyrics": "just words"})
	got := r.fetcher(nil).Fetch(bg, track)
	if got.Plain != "just words" || got.Synced != "" || got.Provider != "lrclib" {
		t.Fatalf("%+v", got)
	}
}

func TestLRCLIBSearchMatchGate(t *testing.T) {
	r := newRig(t)
	r.h["/api/search"] = jsonBody([]map[string]any{
		{"trackName": "Other Song", "artistName": "Billie", "duration": 210, "syncedLyrics": goodLRC},
		{"trackName": "Birds", "artistName": "Someone Else", "duration": 210, "syncedLyrics": goodLRC},
		{"trackName": "Birds", "artistName": "Billie", "duration": 300, "syncedLyrics": goodLRC},
		{"trackName": "Birds (Live)", "artistName": "Billie", "duration": 205, "plainLyrics": "p", "syncedLyrics": goodLRC},
	})
	got := r.fetcher(nil).Fetch(bg, track)
	if got.Provider != "lrclib-search" || got.Synced != goodLRC {
		t.Fatalf("%+v", got)
	}
	r.h["/api/search"] = jsonBody([]map[string]any{{"trackName": "Birds", "artistName": "Billie", "duration": 300, "syncedLyrics": goodLRC}})
	if got = r.fetcher(nil).Fetch(bg, track); got.Synced != "" {
		t.Fatalf("a 300 s match for a 210 s track was accepted: %+v", got)
	}
}

func TestLyricsPlusAndBoidu(t *testing.T) {
	r := newRig(t)
	r.h["/v2/lyrics/get"] = jsonBody(map[string]any{"metadata": map[string]string{"title": "Totally Different"},
		"lyrics": []map[string]any{{"time": 1000, "text": "a"}, {"time": 5000, "text": "b"}, {"time": 9000, "text": "c"}}})
	r.h["/getLyrics"] = jsonBody(map[string]string{"ttml": `<tt xmlns="x"><body><div><p begin="00:01.5">Hi <span>there</span></p><p begin="5.25s">two</p><p begin="1:00.0">three</p><p>x</p></div></body></tt>`})
	got := r.fetcher(nil).Fetch(bg, track)
	if got.Provider != "boidu" || got.Synced != "[00:01.50]Hi there\n[00:05.25]two\n[01:00.00]three" {
		t.Fatalf("lyricsplus title mismatch must be skipped, boidu used: %+v", got)
	}
	r.h["/v2/lyrics/get"] = jsonBody(map[string]any{"metadata": map[string]string{"title": "Birds"},
		"lyrics": []map[string]any{{"time": 1000, "text": "a"}, {"time": 5000, "text": "b"}, {"time": 9000, "text": "c"}}})
	if got = r.fetcher(nil).Fetch(bg, track); got.Provider != "lyricsplus" || got.Plain != "a\nb\nc" {
		t.Fatalf("%+v", got)
	}
}

func TestGatewayProvider(t *testing.T) {
	r := newRig(t)
	f := r.fetcher(nil)
	f.Gateway = func(context.Context, meta.Track) (string, string, error) { return "g plain", goodLRC, nil }
	if got := f.Fetch(bg, track); got.Provider != "gateway" || got.Synced != goodLRC || got.Plain != "g plain" {
		t.Fatalf("%+v", got)
	}
}

func TestImplausibleSyncedRejected(t *testing.T) {
	r := newRig(t)
	two := "[00:01.00]a\n[00:02.00]b"
	r.h["/api/get"] = jsonBody(map[string]string{"plainLyrics": "p", "syncedLyrics": two})
	if got := r.fetcher(nil).Fetch(bg, track); got.Synced != "" {
		t.Fatalf("two timed lines must be rejected: %+v", got)
	}
	// duration + 31 s is rejected, duration + 30 s is allowed
	for stamp, ok := range map[string]bool{"[04:01.00]": false, "[04:00.00]": true} {
		lrc := "[00:01.00]a\n[00:02.00]b\n[00:03.00]c\n" + stamp + "end"
		r.h["/api/get"] = jsonBody(map[string]string{"syncedLyrics": lrc})
		got := r.fetcher(nil).Fetch(bg, track)
		if (got.Synced != "") != ok {
			t.Fatalf("%s: %+v", stamp, got)
		}
	}
}

func TestChainTimeoutIsBounded(t *testing.T) {
	r := newRig(t)
	r.h["/api/get"], r.h["/api/search"] = hang, hang
	r.h["/v2/lyrics/get"] = jsonBody(map[string]any{"metadata": map[string]string{"title": "Birds"},
		"lyrics": []map[string]any{{"time": 1000, "text": "a"}, {"time": 5000, "text": "b"}, {"time": 9000, "text": "c"}}})
	start := time.Now()
	got := r.fetcher(nil).Fetch(bg, track)
	if time.Since(start) > 2*time.Second || got.Provider != "lyricsplus" {
		t.Fatalf("%v %+v", time.Since(start), got)
	}
	// the first hung request marks LRCLIB dead: no other shape is tried
	if n := r.count("/api/get") + r.count("/api/search"); n != 1 {
		t.Fatalf("lrclib was asked %d times after it timed out", n)
	}
}

func TestNoNegativeCacheOnError(t *testing.T) {
	r := newRig(t)
	r.h["/api/get"] = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", 500) }
	cache := OpenCache(fp.Join(t.TempDir(), "c.json"))
	if got := r.fetcher(cache).Fetch(bg, track); got.Plain != "" || got.Synced != "" {
		t.Fatalf("%+v", got)
	}
	if _, _, _, ok := cache.Get(track); ok {
		t.Fatal("a result produced while a provider errored was cached")
	}
	// control: nobody errors -> the negative IS cached
	r2 := newRig(t)
	cache2 := OpenCache("")
	r2.fetcher(cache2).Fetch(bg, track)
	if _, _, _, ok := cache2.Get(track); !ok {
		t.Fatal("a clean miss was not cached")
	}
	// plain-only is not cached either while a provider errored
	r.h["/api/search"] = jsonBody([]map[string]any{{"trackName": "Birds", "artistName": "Billie", "duration": 210, "plainLyrics": "words"}})
	if got := r.fetcher(cache).Fetch(bg, track); got.Plain != "words" {
		t.Fatalf("%+v", got)
	}
	if _, _, _, ok := cache.Get(track); ok {
		t.Fatal("plain-only cached after an error")
	}
}

func TestCacheHitSkipsProviders(t *testing.T) {
	r := newRig(t)
	cache := OpenCache(fp.Join(t.TempDir(), "c.json"))
	cache.Put(track, "p", goodLRC, "lrclib")
	if got := r.fetcher(cache).Fetch(bg, track); got.Synced != goodLRC || got.Provider != "lrclib" || len(r.hits) != 0 {
		t.Fatalf("%+v %v", got, r.hits)
	}
	// a cached synced entry that fails the gate is ignored
	cache.Put(track, "p", "[00:01.00]a", "x")
	r.h["/api/get"] = jsonBody(map[string]string{"syncedLyrics": goodLRC})
	if got := r.fetcher(cache).Fetch(bg, track); got.Synced != goodLRC {
		t.Fatalf("%+v", got)
	}
}

func TestCacheKey(t *testing.T) {
	if Key(meta.Track{ISRC: " usum7 ", Title: "x"}) != "isrc:USUM7" {
		t.Fatal(Key(meta.Track{ISRC: " usum7 "}))
	}
	if k := Key(meta.Track{Title: " Birds ", Artist: "Billie", DurationMs: 210000}); k != "ta:birds|billie|42" {
		t.Fatal(k)
	}
}

func TestCacheTTLAndCap(t *testing.T) {
	path := fp.Join(t.TempDir(), "c.json")
	c := OpenCache(path)
	now := time.Unix(1_000_000_000, 0)
	c.now = func() time.Time { return now }
	c.Put(track, "p", "", "lrclib")
	re := OpenCache(path)
	re.now = c.now
	if _, _, _, ok := re.Get(track); !ok {
		t.Fatal("not persisted")
	}
	c.now = func() time.Time { return now.Add(7*24*time.Hour + time.Minute) }
	if _, _, _, ok := c.Get(track); ok {
		t.Fatal("plain entry should expire after 7 days")
	}
	c.Put(track, "", goodLRC, "lrclib")
	c.now = func() time.Time { return now.Add(60 * 24 * time.Hour) }
	if _, _, _, ok := c.Get(track); !ok {
		t.Fatal("synced entry should live 90 days")
	}

	c = OpenCache("")
	for i := 0; i < MaxEntries; i++ {
		c.set("k"+string(rune('a'+i%26))+time.Duration(i).String(), entry{Plain: "x", At: int64(1000 + i)})
	}
	c.now = func() time.Time { return time.Unix(5000, 0) }
	c.Put(track, "p", "", "x")
	if len(c.entries) != MaxEntries {
		t.Fatalf("len %d", len(c.entries))
	}
	if _, ok := c.entries["ka"+time.Duration(0).String()]; ok {
		t.Fatal("the oldest entry survived")
	}
	if _, ok := c.entries[Key(track)]; !ok {
		t.Fatal("the new entry was evicted")
	}
}

func TestCorruptCacheStartsEmpty(t *testing.T) {
	path := fp.Join(t.TempDir(), "c.json")
	os.WriteFile(path, []byte("{not json"), 0o644)
	c := OpenCache(path)
	if _, _, _, ok := c.Get(track); ok || len(c.entries) != 0 {
		t.Fatal("corrupt file should be empty")
	}
	c.Put(track, "p", "", "x")
	if _, _, _, ok := OpenCache(path).Get(track); !ok {
		t.Fatal("cache unusable after corrupt start")
	}
	var nilCache *Cache
	nilCache.Put(track, "p", "", "x")
	if _, _, _, ok := nilCache.Get(track); ok {
		t.Fatal("nil cache hit")
	}
}

func TestGatewayErrorIsProviderError(t *testing.T) {
	r := newRig(t)
	f := r.fetcher(OpenCache(""))
	f.Gateway = func(context.Context, meta.Track) (string, string, error) { return "", "", errors.New("503") }
	f.Fetch(bg, track)
	if _, _, _, ok := f.Cache.Get(track); ok {
		t.Fatal("negative cached despite a gateway error")
	}
}
