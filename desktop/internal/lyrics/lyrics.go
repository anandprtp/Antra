// Package lyrics finds lyrics for a track: a chain of public providers (and the
// free-lane gateway), synced lyrics first, with a small on-disk cache.
package lyrics

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	minSyncedLines = 3
	maxOverrunSec  = 30.0
	bodyLimit      = 2 << 20
	defaultTimeout = 15 * time.Second
)

// Result is what Fetch found. Plain and Synced are both empty when nothing was found.
type Result struct{ Plain, Synced, Provider string }

// Fetcher runs the provider chain. The zero value works (real hosts, no cache, no gateway).
type Fetcher struct {
	Gateway func(ctx context.Context, t meta.Track) (plain, synced string, err error)
	Cache   *Cache
	HTTP    *http.Client

	// Base URLs, overridable for tests. Empty means the real host.
	LRCLIB, LRCRed, Boidu string
	LyricsPlus            []string
	Timeout               time.Duration // per provider; 0 = 15 s
}

var sharedHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second,
	ResponseHeaderTimeout: 30 * time.Second,
}}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return strings.TrimRight(v, "/")
}

type provider struct {
	name string
	run  func(ctx context.Context) (plain, synced string, err error)
}

// Fetch walks the chain. The first synced candidate that passes the gate wins;
// the first plain one is kept as a fallback. It never returns an error.
func (f *Fetcher) Fetch(ctx context.Context, t meta.Track) Result {
	if plain, synced, prov, ok := f.Cache.Get(t); ok && (synced == "" || plausible(t, synced)) {
		return Result{plain, synced, prov}
	}
	var best Result
	dead := map[string]bool{}
	errored := false
	for _, p := range f.chain(t) {
		if ctx.Err() != nil {
			errored = true
			break
		}
		host, _, _ := strings.Cut(p.name, "-")
		if dead[host] {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, f.timeout())
		plain, synced, err := p.run(pctx)
		cancel()
		if err != nil {
			errored = true
			var ne net.Error
			if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) {
				dead[host] = true
			}
			continue
		}
		plain, synced = strings.TrimSpace(plain), StripWordTags(strings.TrimSpace(synced))
		if plain == "" && synced == "" {
			continue
		}
		if synced != "" && !plausible(t, synced) {
			continue
		}
		if synced != "" {
			f.Cache.Put(t, plain, synced, p.name)
			return Result{plain, synced, p.name}
		}
		if best.Plain == "" {
			best = Result{plain, "", p.name}
		}
	}
	if !errored {
		f.Cache.Put(t, best.Plain, "", best.Provider)
	}
	return best
}

func (f *Fetcher) timeout() time.Duration {
	if f.Timeout > 0 {
		return f.Timeout
	}
	return defaultTimeout
}

func (f *Fetcher) chain(t meta.Track) []provider {
	lrclib := orDefault(f.LRCLIB, "https://lrclib.net")
	c := []provider{{"lrclib", func(ctx context.Context) (string, string, error) { return f.lrclibGet(ctx, lrclib, t, true) }}}
	if t.Album != "" {
		c = append(c, provider{"lrclib-noalbum", func(ctx context.Context) (string, string, error) { return f.lrclibGet(ctx, lrclib, t, false) }})
	}
	c = append(c, provider{"lrclib-search", func(ctx context.Context) (string, string, error) { return f.lrclibSearch(ctx, lrclib, t, t.Title) }})
	if s := simplifyTitle(t.Title); s != "" && !strings.EqualFold(s, t.Title) {
		c = append(c, provider{"lrclib-simplified", func(ctx context.Context) (string, string, error) { return f.lrclibSearch(ctx, lrclib, t, s) }})
	}
	if isrc := strings.ToUpper(strings.TrimSpace(t.ISRC)); isrc != "" {
		c = append(c, provider{"lrcred", func(ctx context.Context) (string, string, error) { return f.lrcred(ctx, isrc) }})
	}
	c = append(c, provider{"lyricsplus", func(ctx context.Context) (string, string, error) { return f.lyricsplus(ctx, t) }})
	if f.Gateway != nil {
		c = append(c, provider{"gateway", func(ctx context.Context) (string, string, error) { return f.Gateway(ctx, t) }})
	}
	c = append(c, provider{"boidu", func(ctx context.Context) (string, string, error) { return f.boidu(ctx, t) }})
	return c
}

// plausible rejects synced lyrics that are probably for another recording.
func plausible(t meta.Track, synced string) bool {
	if timedLines(synced) < minSyncedLines {
		return false
	}
	if last, ok := lastSeconds(synced); ok && t.DurationMs > 0 && last > float64(t.DurationMs)/1000+maxOverrunSec {
		return false
	}
	return true
}

// get returns the status and body; a 5xx or 429 is an error (it must stop a cache write), other statuses are not.
func (f *Fetcher) get(ctx context.Context, base, path string, q url.Values) (int, []byte, error) {
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "Antra")
	hc := f.HTTP
	if hc == nil {
		hc = sharedHTTP
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, bodyLimit))
	if err != nil {
		return 0, nil, err
	}
	if resp.StatusCode >= 500 || resp.StatusCode == 429 {
		return resp.StatusCode, nil, fmt.Errorf("lyrics: HTTP %d from %s", resp.StatusCode, base)
	}
	return resp.StatusCode, b, nil
}

func (f *Fetcher) lrclibGet(ctx context.Context, base string, t meta.Track, withAlbum bool) (string, string, error) {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("artist_name", primaryArtist(t))
	set("track_name", t.Title)
	if t.DurationMs >= 1000 {
		set("duration", strconv.Itoa(t.DurationMs/1000))
	}
	if withAlbum {
		set("album_name", t.Album)
	}
	code, b, err := f.get(ctx, base, "/api/get", q)
	if err != nil || code != 200 {
		return "", "", err
	}
	var d struct{ PlainLyrics, SyncedLyrics string }
	if err := json.Unmarshal(b, &d); err != nil {
		return "", "", err
	}
	return d.PlainLyrics, d.SyncedLyrics, nil
}

func (f *Fetcher) lrclibSearch(ctx context.Context, base string, t meta.Track, title string) (string, string, error) {
	artist := primaryArtist(t)
	code, b, err := f.get(ctx, base, "/api/search", url.Values{"q": {strings.TrimSpace(artist + " " + title)}})
	if err != nil || code != 200 {
		return "", "", err
	}
	var items []struct {
		TrackName, ArtistName, PlainLyrics, SyncedLyrics string
		Duration                                         float64
	}
	if json.Unmarshal(b, &items) != nil {
		return "", "", nil
	}
	if len(items) > 10 {
		items = items[:10]
	}
	dur := float64(t.DurationMs) / 1000
	fallback := ""
	for _, it := range items {
		if tokensOverlap(title, it.TrackName) < 0.6 || artist != "" && tokensOverlap(artist, it.ArtistName) < 0.4 {
			continue
		}
		if dur > 0 && it.Duration > 0 && abs(dur-it.Duration) > 15 {
			continue
		}
		if it.SyncedLyrics != "" {
			return it.PlainLyrics, it.SyncedLyrics, nil
		}
		if it.PlainLyrics != "" && fallback == "" {
			fallback = it.PlainLyrics
		}
	}
	return fallback, "", nil
}

func (f *Fetcher) lrcred(ctx context.Context, isrc string) (string, string, error) {
	base := orDefault(f.LRCRed, "https://lrc.red")
	code, b, err := f.get(ctx, base, "/s/"+url.PathEscape(isrc)+".lrc", nil)
	if err != nil || code != 200 || !strings.HasPrefix(strings.TrimLeft(string(b), " \t\r\n"), "[") {
		return "", "", err
	}
	synced := StripWordTags(string(b))
	return plainFromLRC(synced), synced, nil
}

func (f *Fetcher) lyricsplus(ctx context.Context, t meta.Track) (string, string, error) {
	hosts := f.LyricsPlus
	if len(hosts) == 0 {
		hosts = []string{"https://lyricsplus.binimum.org", "https://lyricsplus.prjktla.my.id"}
	}
	q := url.Values{"title": {t.Title}, "artist": {primaryArtist(t)}}
	if t.ISRC != "" {
		q.Set("isrc", t.ISRC)
	}
	if t.DurationMs >= 1000 {
		q.Set("duration", strconv.Itoa(t.DurationMs/1000))
	}
	var lastErr error
	for _, h := range hosts {
		code, b, err := f.get(ctx, strings.TrimRight(h, "/"), "/v2/lyrics/get", q)
		if err != nil {
			if ctx.Err() != nil {
				return "", "", err
			}
			lastErr = err
			continue
		}
		if code != 200 {
			continue
		}
		var d struct {
			Metadata struct{ Title string }
			Lyrics   []struct {
				Time float64
				Text string
			}
		}
		if err := json.Unmarshal(b, &d); err != nil {
			return "", "", err
		}
		if d.Metadata.Title != "" && tokensOverlap(t.Title, d.Metadata.Title) < 0.6 {
			continue
		}
		lines := make([]Line, 0, len(d.Lyrics))
		for _, l := range d.Lyrics {
			lines = append(lines, Line{int(l.Time), l.Text})
		}
		if plain, synced := LinesToLRC(lines); synced != "" {
			return plain, synced, nil
		}
		return "", "", nil
	}
	return "", "", lastErr
}

func (f *Fetcher) boidu(ctx context.Context, t meta.Track) (string, string, error) {
	q := url.Values{"s": {t.Title}, "a": {primaryArtist(t)}}
	if t.DurationMs >= 1000 {
		q.Set("d", strconv.Itoa(t.DurationMs/1000))
	}
	// uncached queries need a key upstream, so most misses are a 401: treated as "none"
	code, b, err := f.get(ctx, orDefault(f.Boidu, "https://lyrics-api.boidu.dev"), "/getLyrics", q)
	if err != nil || code != 200 {
		return "", "", err
	}
	var d struct{ TTML string }
	if json.Unmarshal(b, &d) != nil || d.TTML == "" {
		return "", "", nil
	}
	lines, err := ttmlLines(d.TTML)
	if err != nil {
		return "", "", nil
	}
	plain, synced := LinesToLRC(lines)
	return plain, synced, nil
}

// ttmlLines is the start time and text of every <p begin=...> in a TTML document.
func ttmlLines(doc string) ([]Line, error) {
	dec := xml.NewDecoder(strings.NewReader(doc))
	dec.Strict = false
	var out []Line
	depth, ms := 0, 0
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if depth > 0 {
				depth++
			} else if e.Name.Local == "p" {
				for _, a := range e.Attr {
					if a.Name.Local == "begin" {
						if s, ok := ttmlSeconds(a.Value); ok {
							depth, ms = 1, int(s*1000)
							text.Reset()
						}
					}
				}
			}
		case xml.CharData:
			if depth > 0 {
				text.Write(e)
			}
		case xml.EndElement:
			if depth > 0 {
				if depth--; depth == 0 {
					out = append(out, Line{ms, text.String()})
				}
			}
		}
	}
}

func ttmlSeconds(v string) (float64, bool) {
	secs := 0.0
	for _, p := range strings.Split(strings.TrimSuffix(strings.TrimSpace(v), "s"), ":") {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return 0, false
		}
		secs = secs*60 + n
	}
	return secs, true
}

var (
	parens    = regexp.MustCompile(`\(.*?\)|\[.*?\]`)
	nonWord   = regexp.MustCompile(`[^\p{L}\p{N}_\s]`)
	featTag   = regexp.MustCompile(`(?i)\s*[\(\[](feat\.?|ft\.?|with|featuring)[^\)\]]*[\)\]]`)
	dashTag   = regexp.MustCompile(`(?i)\s*-\s*(\d{4}\s+)?(remaster(ed)?|single version|album version|radio edit)\b.*$`)
	bracketed = regexp.MustCompile(`(?i)\s*[\(\[][^\)\]]*(remaster|version|edit)[^\)\]]*[\)\]]`)
)

func norm(s string) []string {
	s = nonWord.ReplaceAllString(parens.ReplaceAllString(strings.ToLower(s), " "), " ")
	return strings.Fields(s)
}

// tokensOverlap is the share of the shorter side's words found in the other.
func tokensOverlap(a, b string) float64 {
	ta, tb := map[string]bool{}, map[string]bool{}
	for _, w := range norm(a) {
		ta[w] = true
	}
	for _, w := range norm(b) {
		tb[w] = true
	}
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	n := 0
	for w := range ta {
		if tb[w] {
			n++
		}
	}
	return float64(n) / float64(min(len(ta), len(tb)))
}

// simplifyTitle drops feat credits and version/remaster tags.
func simplifyTitle(t string) string {
	t = featTag.ReplaceAllString(t, "")
	t = dashTag.ReplaceAllString(t, "")
	t = bracketed.ReplaceAllString(t, "")
	return strings.TrimSpace(t)
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
