package direct

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Captured 2026-12-05 from music.youtube.com: WEB_REMIX 1.20251015.03.00 with the songs filter.
const (
	songsParams = "EgWKAQIIAWoKEAkQBRAKEAMQBA=="
	webRemixVer = "1.20251015.03.00"
	itKey       = "AIzaSyC9XL3ZjWddXya6X74dJoCTL-WEYFDNX30"
	itUA        = "com.google.ios.youtube/20.10.4 (Apple Vision Pro; U; CPU OS 1_0 like Mac OS X)"
	webUA       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"
	ytChunk     = 4 << 20
)

var visitorRE = regexp.MustCompile(`Cg[A-Za-z0-9_%-]{40,}`)

// YouTube is YouTube Music as a source; only opus and mp3 jobs may use it.
// The player call is the unofficial VISIONOS client (ported from the Python app); YouTube can retire it.
type YouTube struct {
	SearchURL, PlayerURL, VisitorURL string
	HTTP                             *http.Client

	mu      sync.Mutex
	visitor string
	visAt   time.Time
	info    map[string]ytInfo // videoId|fmt
}

type ytInfo struct {
	url      string
	itag     int
	kbps     int
	length   int64
	validTil time.Time
}

func NewYouTube() *YouTube {
	return &YouTube{
		SearchURL:  "https://music.youtube.com/youtubei/v1/search?prettyPrint=false",
		PlayerURL:  "https://music.youtube.com/youtubei/v1/player?key=" + itKey,
		VisitorURL: "https://www.youtube.com/sw.js_data",
		HTTP:       newHTTP(),
		info:       map[string]ytInfo{},
	}
}

func (y *YouTube) Name() string { return "youtube" }

func wanted(f format.Format) (string, bool) {
	if f == format.Opus || f == format.MP3 {
		return string(f), true
	}
	return "", false
}

func (y *YouTube) postJSON(ctx context.Context, url string, body any, hdr map[string]string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := y.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("youtube: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

func (y *YouTube) Search(ctx context.Context, t meta.Track, f format.Format) ([]Result, error) {
	fm, ok := wanted(f)
	if !ok {
		return nil, fmt.Errorf("youtube: not used for %s (opus and mp3 only)", f)
	}
	q := strings.TrimSpace(t.Title + " " + t.Artist)
	body := map[string]any{
		"context": map[string]any{"client": map[string]any{"clientName": "WEB_REMIX", "clientVersion": webRemixVer, "hl": "en", "gl": "US"}},
		"query":   q, "params": songsParams,
	}
	var resp any
	if err := y.postJSON(ctx, y.SearchURL, body, map[string]string{"User-Agent": webUA, "Origin": "https://music.youtube.com"}, &resp); err != nil {
		return nil, err
	}
	var out []Result
	var walk func(any)
	walk = func(n any) {
		switch v := n.(type) {
		case map[string]any:
			if it, ok := v["musicResponsiveListItemRenderer"].(map[string]any); ok {
				if r, ok := ytResult(it, fm); ok && len(out) < 10 {
					out = append(out, r)
				}
				return
			}
			for _, c := range v {
				walk(c)
			}
		case []any:
			for _, c := range v {
				walk(c)
			}
		}
	}
	walk(resp)
	return out, nil
}

func dig(n any, path ...string) any {
	for _, p := range path {
		m, ok := n.(map[string]any)
		if !ok {
			return nil
		}
		n = m[p]
	}
	return n
}

func runs(it map[string]any, col int) []map[string]any {
	cols, _ := it["flexColumns"].([]any)
	if col >= len(cols) {
		return nil
	}
	rs, _ := dig(cols[col], "musicResponsiveListItemFlexColumnRenderer", "text", "runs").([]any)
	var out []map[string]any
	for _, r := range rs {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

var durRE = regexp.MustCompile(`^(?:(\d+):)?(\d+):(\d{2})$`)

func ytResult(it map[string]any, fm string) (Result, bool) {
	id, _ := dig(it, "playlistItemData", "videoId").(string)
	tr := runs(it, 0)
	if id == "" || len(tr) == 0 {
		return Result{}, false
	}
	title, _ := tr[0]["text"].(string)
	var artists []string
	var dur int
	sr := runs(it, 1)
	for _, r := range sr {
		txt, _ := r["text"].(string)
		if m := durRE.FindStringSubmatch(txt); m != nil {
			h, _ := strconv.Atoi(m[1])
			mi, _ := strconv.Atoi(m[2])
			s, _ := strconv.Atoi(m[3])
			dur = ((h*60+mi)*60 + s) * 1000
		} else if pt, _ := dig(r, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType").(string); pt == "MUSIC_PAGE_TYPE_ARTIST" {
			artists = append(artists, txt)
		}
	}
	if len(artists) == 0 && len(sr) > 0 { // no linked artist: the first run is still the best guess
		if txt, _ := sr[0]["text"].(string); txt != "" {
			artists = []string{txt}
		}
	}
	c := Result{Source: "youtube", ID: id, Extra: map[string]string{"fmt": fm}}
	c.Title, c.Artists, c.DurationMs = title, artists, dur
	if bs, _ := it["badges"].([]any); bs != nil {
		for _, b := range bs {
			if dig(b, "musicInlineBadgeRenderer", "icon", "iconType") == "MUSIC_EXPLICIT_BADGE" {
				t := true
				c.Explicit = &t
			}
		}
	}
	return c, true
}

// visitorID returns the cached visitor id, fetching a fresh one when refresh is set or it is over an hour old.
func (y *YouTube) visitorID(ctx context.Context, refresh bool) (string, error) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if !refresh && y.visitor != "" && time.Since(y.visAt) < time.Hour {
		return y.visitor, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, y.VisitorURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", webUA)
	resp, err := y.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	v := visitorRE.Find(b)
	if v == nil {
		return "", errors.New("youtube: no visitor id")
	}
	y.visitor, y.visAt = string(v), time.Now()
	return y.visitor, nil
}

type playerResp struct {
	PlayabilityStatus struct{ Status, Reason string }
	StreamingData     struct {
		AdaptiveFormats []struct {
			Itag          int
			URL           string
			Bitrate       int
			ContentLength string
		}
	}
}

// player asks for the stream of one video: itag 251 for opus, 140 (else 251) for mp3.
func (y *YouTube) player(ctx context.Context, id, fm string) (ytInfo, error) {
	key := id + "|" + fm
	y.mu.Lock()
	if c, ok := y.info[key]; ok && time.Now().Before(c.validTil) {
		y.mu.Unlock()
		return c, nil
	}
	y.mu.Unlock()
	var p playerResp
	for attempt := 0; attempt < 2; attempt++ {
		vis, err := y.visitorID(ctx, attempt > 0)
		if err != nil {
			return ytInfo{}, err
		}
		p = playerResp{}
		body := map[string]any{
			"context": map[string]any{"client": map[string]any{
				"clientName": "VISIONOS", "clientVersion": "1.02", "osName": "VISION_OS", "osVersion": "1.0",
				"deviceMake": "Apple", "deviceModel": "RealityDevice14,1", "platform": "MOBILE",
				"hl": "en", "gl": "US", "visitorData": vis,
			}},
			"videoId": id, "contentCheckOk": true, "racyCheckOk": true,
		}
		if err := y.postJSON(ctx, y.PlayerURL, body, map[string]string{"User-Agent": itUA, "X-Goog-Visitor-Id": vis}, &p); err != nil {
			return ytInfo{}, err
		}
		st := p.PlayabilityStatus.Status
		if st == "OK" {
			break
		}
		if st != "LOGIN_REQUIRED" || attempt == 1 { // a burned visitor id gets one fresh try
			return ytInfo{}, fmt.Errorf("youtube: %s %s", st, p.PlayabilityStatus.Reason)
		}
	}
	order := []int{251}
	if fm == "mp3" {
		order = []int{140, 251}
	}
	for _, itag := range order {
		for _, f := range p.StreamingData.AdaptiveFormats {
			n, _ := strconv.ParseInt(f.ContentLength, 10, 64)
			if f.Itag == itag && f.URL != "" && n > 0 {
				c := ytInfo{url: f.URL, itag: itag, kbps: int(float64(f.Bitrate)/1000 + 0.5), length: n, validTil: time.Now().Add(30 * time.Minute)}
				y.mu.Lock()
				y.info[key] = c
				y.mu.Unlock()
				return c, nil
			}
		}
	}
	return ytInfo{}, errors.New("youtube: no audio stream")
}

// Identity is the itag and length Open will serve (the player answer is cached, so Open reuses it).
func (y *YouTube) Identity(ctx context.Context, r Result) (string, error) {
	in, err := y.player(ctx, r.ID, r.Extra["fmt"])
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("itag%d:%d", in.itag, in.length), nil
}

// Open reads from byte from to the end as consecutive 4 MiB ranged GETs. A range that
// answers short ends the stream early, so Fetch's own length check sees the gap.
func (y *YouTube) Open(ctx context.Context, r Result, from int64) (*freelane.Stream, error) {
	fm := r.Extra["fmt"] // nil Extra reads as ""
	if fm != "opus" && fm != "mp3" {
		return nil, fmt.Errorf("youtube: not used for %q (opus and mp3 only)", fm)
	}
	in, err := y.player(ctx, r.ID, fm)
	if err != nil {
		return nil, err
	}
	if from >= in.length {
		return nil, &freelane.BadRangeError{Size: in.length}
	}
	rd := &ytReader{ctx: ctx, y: y, url: in.url, pos: from, total: in.length}
	if err := rd.next(); err != nil { // fail on open, not on the first Read
		return nil, err
	}
	status := 200
	if from > 0 {
		status = 206
	}
	ct := "audio/mp4"
	if in.itag == 251 {
		ct = "audio/webm"
	}
	return &freelane.Stream{Body: rd, Status: status, ContentType: ct, Total: in.length, Start: from}, nil
}

type ytReader struct {
	ctx        context.Context
	y          *YouTube
	url        string
	pos, total int64
	cur        io.ReadCloser
	want, got  int64
}

func (r *ytReader) next() error {
	if err := checkMediaURL(r.url); err != nil {
		return err
	}
	end := min(r.pos+ytChunk, r.total) - 1
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", r.pos, end))
	resp, err := r.y.HTTP.Do(req)
	if err != nil {
		return err
	}
	if resp.StatusCode != 206 && !(resp.StatusCode == 200 && r.pos == 0) { // a 200 at pos>0 is the whole file: never append it
		resp.Body.Close()
		return fmt.Errorf("youtube: media HTTP %d for a range at %d", resp.StatusCode, r.pos)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		var a int64
		if _, err := fmt.Sscanf(cr, "bytes %d-", &a); err != nil || a != r.pos {
			resp.Body.Close()
			return fmt.Errorf("youtube: Content-Range %q does not start at %d", cr, r.pos)
		}
	}
	r.want, r.got = end-r.pos+1, 0
	r.cur = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, r.want+1), resp.Body} // one extra byte exposes an over-long answer
	return nil
}

func (r *ytReader) Read(p []byte) (int, error) {
	for {
		if r.cur == nil {
			if r.pos >= r.total {
				return 0, io.EOF
			}
			if err := r.next(); err != nil {
				return 0, err
			}
		}
		n, err := r.cur.Read(p)
		r.got += int64(n)
		r.pos += int64(n)
		if r.got > r.want {
			r.cur.Close()
			r.cur = nil
			return 0, errors.New("youtube: range answered with more bytes than asked")
		}
		if err == io.EOF {
			r.cur.Close()
			r.cur = nil
			if r.got < r.want {
				return n, io.ErrUnexpectedEOF
			}
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (r *ytReader) Close() error {
	if r.cur != nil {
		return r.cur.Close()
	}
	return nil
}
