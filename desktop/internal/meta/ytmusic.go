package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

// WEB_REMIX is the client of the public music.youtube.com web player. The
// version is the one captured 2026-12-05; YouTube accepts older ones.
const (
	ytBase    = "https://music.youtube.com/youtubei/v1"
	ytVersion = "1.20251015.03.00"
	ytUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"
)

var (
	ytClockRe = regexp.MustCompile(`^(?:(\d+):)?(\d+):(\d{2})$`)
	ytYearRe  = regexp.MustCompile(`^\d{4}$`)
	ytSizeRe  = regexp.MustCompile(`=w\d+-h\d+`)
)

// YTMusic loads albums, playlists and single songs from YouTube Music's
// public browse and next calls. Nothing here carries an ISRC: a track is
// known by its videoId only.
type YTMusic struct {
	HTTP *http.Client
	Base string // empty = the real youtubei/v1
}

func (y YTMusic) client() *http.Client {
	if y.HTTP != nil {
		return y.HTTP
	}
	return newClient()
}

func (y YTMusic) post(ctx context.Context, call string, body map[string]any) (map[string]any, error) {
	base := y.Base
	if base == "" {
		base = ytBase
	}
	body["context"] = map[string]any{"client": map[string]any{"clientName": "WEB_REMIX", "clientVersion": ytVersion, "hl": "en", "gl": "US"}}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	status, resp, err := fetch(ctx, y.client(), http.MethodPost, base+"/"+call+"?prettyPrint=false", http.Header{
		"Content-Type": {"application/json"}, "Origin": {"https://music.youtube.com"}, "User-Agent": {ytUA}}, b)
	if err != nil {
		return nil, fmt.Errorf("youtube music: %w", err)
	}
	if status < 200 || status > 299 {
		return nil, statusErr("youtube music", status)
	}
	var out map[string]any
	if err := json.Unmarshal(resp, &out); err != nil {
		return nil, fmt.Errorf("youtube music: unreadable answer: %w", err)
	}
	return out, nil
}

// Load implements Loader.
func (y YTMusic) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := y.load(ctx, l)
	return stampRelease(r, string(l.Kind)), err
}

func (y YTMusic) load(ctx context.Context, l links.Link) (Release, error) {
	switch l.Kind {
	case links.Track:
		return y.loadTrack(ctx, l.ID)
	case links.Album, links.Playlist:
		return y.loadList(ctx, l)
	}
	return Release{}, fmt.Errorf("youtube music: unsupported link kind %q", l.Kind)
}

func (y YTMusic) loadTrack(ctx context.Context, id string) (Release, error) {
	resp, err := y.post(ctx, "next", map[string]any{"videoId": id})
	if err != nil {
		return Release{}, err
	}
	var found map[string]any
	ytWalk(resp, func(k string, v map[string]any) bool {
		if k == "playlistPanelVideoRenderer" && v["videoId"] == id {
			found = v
			return true
		}
		return false
	})
	if found == nil {
		return Release{}, fmt.Errorf("youtube music: no song found for that link")
	}
	t := Track{YouTubeID: id, Source: string(links.YouTubeMusic), Title: ytText(found["title"])}
	if t.Title == "" {
		return Release{}, fmt.Errorf("youtube music: the song has no title")
	}
	var album string
	for _, r := range ytRuns(found["longBylineText"]) {
		txt, _ := r["text"].(string)
		switch ytPageType(r) {
		case "MUSIC_PAGE_TYPE_ARTIST":
			t.Artists = append(t.Artists, txt)
		case "MUSIC_PAGE_TYPE_ALBUM":
			album = txt
		default:
			if ytYearRe.MatchString(txt) {
				t.Year, _ = strconv.Atoi(txt)
			}
		}
	}
	t.Album = album
	t.DurationMs = ytClockMs(ytText(found["lengthText"]))
	t.ArtURL = ytArt(found["thumbnail"])
	ytFinishArtists(&t, ytRuns(found["longBylineText"]))
	if t.Year > 0 {
		t.ReleaseDate = strconv.Itoa(t.Year)
	}
	return Release{Service: links.YouTubeMusic, Kind: links.Track, Title: t.Title, Artist: t.Artist, ArtURL: t.ArtURL, Date: t.ReleaseDate, Tracks: []Track{t}}, nil
}

// loadList walks browse VL<list id>: the first page, then continuation tokens.
func (y YTMusic) loadList(ctx context.Context, l links.Link) (Release, error) {
	resp, err := y.post(ctx, "browse", map[string]any{"browseId": "VL" + l.ID})
	if err != nil {
		return Release{}, err
	}
	head := ytHeader(resp)
	r := Release{Service: links.YouTubeMusic, Kind: l.Kind, Title: head.title, Artist: head.owner, ArtURL: head.art}
	items, token := ytShelf(resp)
	seen := map[string]bool{}
	prevFirst := ""
	for page := 1; ; page++ {
		if len(items) == 0 {
			break
		}
		if first := ytVideoID(items[0]); first == prevFirst && page > 1 {
			break // the server handed the same page again
		} else {
			prevFirst = first
		}
		for _, it := range items {
			t, ok := ytItemTrack(it)
			if !ok {
				continue
			}
			if len(r.Tracks) == maxTracks {
				r.Truncated, r.Note = true, "limited to 5000 tracks"
				break
			}
			t.TrackNumber = len(r.Tracks) + 1
			r.Tracks = append(r.Tracks, t)
		}
		if r.Truncated || token == "" || seen[token] {
			break
		}
		if page == maxPages {
			r.Truncated, r.Note = true, "stopped at 200 pages"
			break
		}
		seen[token] = true
		next, err := y.post(ctx, "browse", map[string]any{"continuation": token})
		if err != nil {
			r.Truncated, r.Note = true, "stopped early: "+strings.TrimPrefix(err.Error(), "youtube music: ")
			break
		}
		items, token = ytContinuation(next)
	}
	if len(r.Tracks) == 0 {
		if r.Truncated {
			return Release{}, fmt.Errorf("youtube music: %s", r.Note)
		}
		return Release{}, fmt.Errorf("youtube music: no songs found in that list (it may be private or empty)")
	}
	if l.Kind == links.Album || r.Title == "" {
		// an album list has no header in the answer: its songs name the album
		for _, t := range r.Tracks {
			if t.Album != "" {
				if l.Kind == links.Album {
					r.Title = t.Album
				}
				break
			}
		}
		if l.Kind == links.Album {
			r.Artist = r.Tracks[0].Artist
			r.ArtURL = r.Tracks[0].ArtURL
			for i := range r.Tracks {
				if r.Tracks[i].Album == "" {
					r.Tracks[i].Album = r.Title
				}
				r.Tracks[i].AlbumArtist = r.Artist
			}
		}
		if r.Title == "" {
			r.Title = "YouTube Music playlist"
		}
	}
	return r, nil
}

type ytHead struct{ title, owner, art string }

func ytHeader(resp map[string]any) ytHead {
	var h ytHead
	ytWalk(resp, func(k string, v map[string]any) bool {
		if k == "musicResponsiveHeaderRenderer" || k == "musicDetailHeaderRenderer" {
			h.title = ytText(v["title"])
			h.owner = ytText(v["straplineTextOne"])
			h.art = ytArt(dig(v, "thumbnail", "musicThumbnailRenderer"))
			return h.title != ""
		}
		return false
	})
	if h.title == "" {
		ytWalk(resp, func(k string, v map[string]any) bool {
			if k == "microformatDataRenderer" {
				h.title, _ = v["title"].(string)
				return true
			}
			return false
		})
	}
	return h
}

// ytShelf returns the list items of the first page and its continuation token.
func ytShelf(resp map[string]any) (items []map[string]any, token string) {
	ytWalk(resp, func(k string, v map[string]any) bool {
		if k != "musicPlaylistShelfRenderer" {
			return false
		}
		cs, _ := v["contents"].([]any)
		items, token = ytItems(cs)
		if token == "" {
			token = ytNextToken(v["continuations"])
		}
		return true
	})
	return
}

// ytContinuation reads a continuation answer in either of the two shapes
// YouTube Music uses.
func ytContinuation(resp map[string]any) (items []map[string]any, token string) {
	ytWalk(resp, func(k string, v map[string]any) bool {
		switch k {
		case "appendContinuationItemsAction":
			cs, _ := v["continuationItems"].([]any)
			items, token = ytItems(cs)
			return true
		case "musicPlaylistShelfContinuation":
			cs, _ := v["contents"].([]any)
			items, token = ytItems(cs)
			if token == "" {
				token = ytNextToken(v["continuations"])
			}
			return true
		}
		return false
	})
	return
}

func ytItems(cs []any) (items []map[string]any, token string) {
	for _, c := range cs {
		m, _ := c.(map[string]any)
		if it, ok := m["musicResponsiveListItemRenderer"].(map[string]any); ok {
			items = append(items, it)
		} else if ci, ok := m["continuationItemRenderer"].(map[string]any); ok {
			token, _ = dig(ci, "continuationEndpoint", "continuationCommand", "token").(string)
		}
	}
	return
}

func ytNextToken(cont any) string {
	cs, _ := cont.([]any)
	if len(cs) == 0 {
		return ""
	}
	t, _ := dig(cs[0], "nextContinuationData", "continuation").(string)
	return t
}

func ytVideoID(it map[string]any) string {
	id, _ := dig(it, "playlistItemData", "videoId").(string)
	return id
}

// ytItemTrack maps one list row. Rows with no videoId (removed or greyed
// out) are not songs we can fetch and are skipped.
func ytItemTrack(it map[string]any) (Track, bool) {
	id := ytVideoID(it)
	cols, _ := it["flexColumns"].([]any)
	if id == "" || len(cols) == 0 {
		return Track{}, false
	}
	col := func(i int) []map[string]any {
		if i >= len(cols) {
			return nil
		}
		return ytRuns(dig(cols[i], "musicResponsiveListItemFlexColumnRenderer", "text"))
	}
	title := ""
	if r := col(0); len(r) > 0 {
		title, _ = r[0]["text"].(string)
	}
	if strings.TrimSpace(title) == "" {
		return Track{}, false
	}
	t := Track{Title: title, YouTubeID: id, Source: string(links.YouTubeMusic), ArtURL: ytArt(dig(it, "thumbnail", "musicThumbnailRenderer"))}
	byline := col(1)
	for _, r := range byline {
		if txt, _ := r["text"].(string); txt != "" && ytPageType(r) == "MUSIC_PAGE_TYPE_ARTIST" {
			t.Artists = append(t.Artists, txt)
		}
	}
	ytFinishArtists(&t, byline)
	for _, r := range col(2) {
		if ytPageType(r) == "MUSIC_PAGE_TYPE_ALBUM" {
			t.Album, _ = r["text"].(string)
		}
	}
	if fc, _ := it["fixedColumns"].([]any); len(fc) > 0 {
		t.DurationMs = ytClockMs(ytText(dig(fc[0], "musicResponsiveListItemFixedColumnRenderer", "text")))
	}
	for _, b := range asSlice(it["badges"]) {
		if dig(b, "musicInlineBadgeRenderer", "icon", "iconType") == "MUSIC_EXPLICIT_BADGE" {
			e := true
			t.Explicit = &e
		}
	}
	return t, true
}

// ytFinishArtists sets Artist from the linked artists, else from the first
// run of the byline (a video upload has a channel name, not an artist link).
func ytFinishArtists(t *Track, byline []map[string]any) {
	if len(t.Artists) == 0 && len(byline) > 0 {
		if txt, _ := byline[0]["text"].(string); strings.TrimSpace(txt) != "" {
			t.Artists = []string{txt}
		}
	}
	t.Artist = strings.Join(t.Artists, ", ")
	t.AlbumArtist = t.Artist
}

func asSlice(v any) []any { s, _ := v.([]any); return s }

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

func ytRuns(text any) []map[string]any {
	var out []map[string]any
	for _, r := range asSlice(dig(text, "runs")) {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func ytText(text any) string {
	var sb strings.Builder
	for _, r := range ytRuns(text) {
		s, _ := r["text"].(string)
		sb.WriteString(s)
	}
	return strings.TrimSpace(sb.String())
}

func ytPageType(run map[string]any) string {
	pt, _ := dig(run, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType").(string)
	return pt
}

func ytClockMs(s string) int {
	m := ytClockRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	return ((h*60+mi)*60 + sec) * 1000
}

// ytArt takes the last (largest) thumbnail, https only, and asks Google's
// image host for 544 px instead of the 60/120 px of the list.
func ytArt(thumb any) string {
	var best string
	for _, t := range asSlice(dig(thumb, "thumbnail", "thumbnails")) {
		if u, _ := dig(t, "url").(string); httpsOnly(u) != "" {
			best = u
		}
	}
	if ts := asSlice(dig(thumb, "thumbnails")); best == "" { // the next call keeps them one level up
		for _, t := range ts {
			if u, _ := dig(t, "url").(string); httpsOnly(u) != "" {
				best = u
			}
		}
	}
	if strings.Contains(best, "googleusercontent.com/") {
		best = ytSizeRe.ReplaceAllString(best, "=w544-h544")
	}
	return best
}

// ytWalk visits every map under n depth-first, handing fn each key whose
// value is a map. fn returns true to stop the whole walk.
func ytWalk(n any, fn func(key string, v map[string]any) bool) bool {
	switch v := n.(type) {
	case map[string]any:
		for k, c := range v {
			if m, ok := c.(map[string]any); ok && fn(k, m) {
				return true
			}
			if ytWalk(c, fn) {
				return true
			}
		}
	case []any:
		for _, c := range v {
			if ytWalk(c, fn) {
				return true
			}
		}
	}
	return false
}
