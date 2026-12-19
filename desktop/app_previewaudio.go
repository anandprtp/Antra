package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Short previews for release rows that carry no preview URL of their own (Spotify, and Deezer where its API leaves
// `preview` empty): looked up on the first click, as v2's PreviewTrack did. Deezer by ISRC first, then an iTunes song
// search verified on BOTH title and artist (iTunes happily returns covers). The webview plays the CDN URL directly.

var (
	previewDeezerAPI = "https://api.deezer.com"
	previewITunesAPI = "https://itunes.apple.com"
)

type previewCache struct {
	mu sync.Mutex
	m  map[string]string // key -> URL ("" = known miss); Deezer URLs are signed and expire, so they are not kept
}

var previewLookups = previewCache{m: map[string]string{}}

// PreviewAudio returns a short preview URL for one row of the shown preview, or "" when none is found.
func (a *App) PreviewAudio(releaseID, rowID string) string {
	a.prevMu.Lock()
	var t *meta.Track
	if r := a.previews[releaseID]; r != nil {
		for i := range r.Tracks {
			if r.Tracks[i].RowID == rowID {
				c := r.Tracks[i]
				t = &c
				break
			}
		}
	}
	a.prevMu.Unlock()
	if t == nil {
		return ""
	}
	if t.PreviewURL != "" {
		return t.PreviewURL
	}
	ctx, cancel := context.WithTimeout(a.context(), 15*time.Second)
	defer cancel()
	return lookupPreview(ctx, meta.Client(), t.ISRC, t.Title, t.Artist)
}

func lookupPreview(ctx context.Context, c *http.Client, isrc, title, artist string) string {
	key := strings.ToUpper(isrc) + "\x00" + previewNorm(title) + "\x00" + previewNorm(artist)
	previewLookups.mu.Lock()
	u, known := previewLookups.m[key]
	previewLookups.mu.Unlock()
	if known {
		return u
	}
	if isrc != "" {
		var d struct {
			Preview string `json:"preview"`
		}
		if getPreviewJSON(ctx, c, previewDeezerAPI+"/track/isrc:"+url.PathEscape(isrc), &d) && strings.HasPrefix(d.Preview, "https://") {
			return d.Preview
		}
	}
	u = ""
	if title != "" {
		var r struct {
			Results []struct {
				TrackName, ArtistName, PreviewURL string
			} `json:"results"`
		}
		q := url.Values{"term": {strings.TrimSpace(artist + " " + title)}, "media": {"music"}, "entity": {"song"}, "limit": {"5"}}
		if getPreviewJSON(ctx, c, previewITunesAPI+"/search?"+q.Encode(), &r) {
			for _, it := range r.Results {
				if strings.HasPrefix(it.PreviewURL, "https://") && looseMatch(title, it.TrackName) && (artist == "" || looseMatch(artist, it.ArtistName)) {
					u = it.PreviewURL
					break
				}
			}
		}
	}
	if ctx.Err() == nil { // a timed-out lookup is not a miss
		previewLookups.mu.Lock()
		previewLookups.m[key] = u
		previewLookups.mu.Unlock()
	}
	return u
}

func getPreviewJSON(ctx context.Context, c *http.Client, u string, out any) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false
	}
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK && json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(out) == nil
}

var reAppleAlbum = regexp.MustCompile(`music\.apple\.com/[^/]+/album/(?:[^/]+/)?(\d+)`)

// PreviewAlbumAudio returns a short preview for a Discover album card (its first song that has one), or "".
// An Apple card's URL carries the iTunes collection id (exact lookup); others search the album, verified on name + artist.
func (a *App) PreviewAlbumAudio(pageURL, title, artist string) string {
	ctx, cancel := context.WithTimeout(a.context(), 15*time.Second)
	defer cancel()
	return lookupAlbumPreview(ctx, meta.Client(), pageURL, title, artist)
}

type itItem struct {
	Kind           string `json:"kind"`
	CollectionID   int64  `json:"collectionId"`
	CollectionName string `json:"collectionName"`
	ArtistName     string `json:"artistName"`
	PreviewURL     string `json:"previewUrl"`
}

func itunesQuery(ctx context.Context, c *http.Client, path string, q url.Values) []itItem {
	var r struct {
		Results []itItem `json:"results"`
	}
	getPreviewJSON(ctx, c, previewITunesAPI+path+"?"+q.Encode(), &r)
	return r.Results
}

func firstSongPreview(items []itItem) string {
	for _, it := range items {
		if it.Kind == "song" && strings.HasPrefix(it.PreviewURL, "https://") {
			return it.PreviewURL
		}
	}
	return ""
}

func lookupAlbumPreview(ctx context.Context, c *http.Client, pageURL, title, artist string) string {
	id := ""
	if m := reAppleAlbum.FindStringSubmatch(pageURL); m != nil {
		id = m[1]
	}
	key := "album\x00" + id + "\x00" + previewNorm(title) + "\x00" + previewNorm(artist)
	previewLookups.mu.Lock()
	u, known := previewLookups.m[key]
	previewLookups.mu.Unlock()
	if known {
		return u
	}
	songs := func(cid string) string {
		return firstSongPreview(itunesQuery(ctx, c, "/lookup", url.Values{"id": {cid}, "entity": {"song"}, "limit": {"12"}}))
	}
	if id != "" {
		u = songs(id)
	}
	if u == "" && title != "" {
		for _, al := range itunesQuery(ctx, c, "/search", url.Values{"term": {strings.TrimSpace(artist + " " + title)}, "media": {"music"}, "entity": {"album"}, "limit": {"5"}}) {
			if looseMatch(title, al.CollectionName) && (artist == "" || looseMatch(artist, al.ArtistName)) {
				u = songs(strconv.FormatInt(al.CollectionID, 10))
				break // the top verified album is the answer
			}
		}
	}
	if ctx.Err() == nil {
		previewLookups.mu.Lock()
		previewLookups.m[key] = u
		previewLookups.mu.Unlock()
	}
	return u
}

var (
	rePrevBracket = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)
	rePrevApos    = regexp.MustCompile("[’'`]")
	rePrevNonAlnu = regexp.MustCompile(`[^a-z0-9]+`)
)

// previewNorm (v2's): brackets dropped, apostrophes deleted ("Don't" = "Dont"), the rest folded to spaces.
func previewNorm(s string) string {
	s = rePrevBracket.ReplaceAllString(strings.ToLower(s), " ")
	s = rePrevApos.ReplaceAllString(s, "")
	return strings.TrimSpace(rePrevNonAlnu.ReplaceAllString(s, " "))
}

func looseMatch(a, b string) bool {
	na, nb := previewNorm(a), previewNorm(b)
	return na != "" && nb != "" && (na == nb || strings.Contains(na, nb) || strings.Contains(nb, na))
}
