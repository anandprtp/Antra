package meta

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"unicode"
)

// albumFactsCache keeps one Deezer album read per album id for the life of the app:
// a playlist of one album's songs asks for it once.
var albumFactsCache sync.Map // album id -> deezerAlbumCtx

func (d Deezer) albumFacts(ctx context.Context, id string) (deezerAlbumCtx, error) {
	if v, ok := albumFactsCache.Load(id); ok {
		return v.(deezerAlbumCtx), nil
	}
	var a deezerAlbum
	if err := d.get(ctx, "/album/"+id, &a); err != nil {
		return deezerAlbumCtx{}, err
	}
	if err := deezerFail(a.Error); err != nil {
		return deezerAlbumCtx{}, err
	}
	ac := deezerAlbumCtx{title: a.Title, id: id, upc: a.UPC, label: a.Label, total: a.NbTracks}
	for _, g := range a.Genres.Data {
		if g.Name != "" {
			ac.genres = append(ac.genres, g.Name)
		}
	}
	albumFactsCache.Store(id, ac)
	return ac, nil
}

// albumKey compares album titles loosely: case, punctuation and a bracketed suffix
// ("(Deluxe)", "[Remastered]") do not count.
func albumKey(s string) string {
	if i := strings.IndexAny(s, "(["); i > 0 {
		s = s[:i]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// onAlbum searches Deezer for the track on its own album and returns the hit's full record
// when its ISRC is the track's own.
func (d Deezer) onAlbum(ctx context.Context, t *Track) (Track, bool) {
	clean := func(s string) string { return strings.ReplaceAll(s, `"`, "") }
	q := `artist:"` + clean(t.Artist) + `" track:"` + clean(t.Title) + `" album:"` + clean(t.Album) + `"`
	hits, err := d.SearchTracks(ctx, q)
	if err != nil {
		return Track{}, false
	}
	for i, h := range hits {
		if i == 5 {
			break
		}
		if h.DeezerID == "" || albumKey(h.Album) != albumKey(t.Album) {
			continue
		}
		if full, err := d.TrackByRef(ctx, h.DeezerID); err == nil && strings.EqualFold(full.ISRC, t.ISRC) && full.AlbumID != "" {
			return full, true
		}
	}
	return Track{}, false
}

// FillAlbumFacts fills the tag fields a loader left empty (genre, label, UPC, track total,
// disc and track number) from Deezer by the track's ISRC, as the old app's metadata enricher
// did for Spotify, YouTube Music and SoundCloud links. Genres are always taken; facts that
// belong to one edition (label, UPC, totals, numbers) only when Deezer's album has the same
// title, so a compilation's label never lands on the original album. A guessed ISRC is not
// trusted. It never fails: on any error nothing changes. It reports whether anything changed.
func (d Deezer) FillAlbumFacts(ctx context.Context, t *Track) bool {
	if t.ISRC == "" || t.ISRCGuessed || t.Podcast != nil {
		return false
	}
	if len(t.Genres) > 0 && t.Label != "" && t.UPC != "" && t.TrackTotal > 0 && t.DiscNumber > 0 && t.TrackNumber > 0 {
		return false
	}
	var dt Track
	if t.Source == "deezer" && t.AlbumID != "" && t.DeezerID != "" { // a Deezer link already names its album
		if full, err := d.TrackByRef(ctx, t.DeezerID); err == nil && full.AlbumID == t.AlbumID {
			dt = full
		}
	}
	if dt.AlbumID == "" {
		if hit, err := d.TrackByRef(ctx, "isrc:"+t.ISRC); err == nil && hit.AlbumID != "" && strings.EqualFold(hit.ISRC, t.ISRC) {
			dt = hit
		}
	}
	// Deezer's ISRC lookup often answers with a compilation; look for the same recording on
	// the album the track came from (search by artist, album and title, then confirm the ISRC).
	if t.Album != "" && (dt.AlbumID == "" || albumKey(dt.Album) != albumKey(t.Album)) {
		if hit, ok := d.onAlbum(ctx, t); ok {
			dt = hit
		}
	}
	if dt.AlbumID == "" {
		return false
	}
	ac, err := d.albumFacts(ctx, dt.AlbumID)
	if err == nil && t.Source == "deezer" && dt.AlbumID == t.AlbumID && t.Album == "" {
		t.Album = ac.title
	}
	if err != nil {
		return false
	}
	changed := false
	if len(t.Genres) == 0 && len(ac.genres) > 0 {
		t.Genres, changed = append([]string(nil), ac.genres...), true
	}
	if t.Album != "" && albumKey(t.Album) != albumKey(ac.title) {
		return changed
	}
	fill := func(dst *string, v string) {
		if *dst == "" && v != "" {
			*dst, changed = v, true
		}
	}
	fillN := func(dst *int, v int) {
		if *dst == 0 && v > 0 {
			*dst, changed = v, true
		}
	}
	fill(&t.Label, ac.label)
	fill(&t.UPC, ac.upc)
	fillN(&t.TrackTotal, ac.total)
	fillN(&t.DiscNumber, dt.DiscNumber)
	fillN(&t.TrackNumber, dt.TrackNumber)
	return changed
}

// itunesSearchBase is the iTunes Search API; tests point it at a fake.
var itunesSearchBase = "https://itunes.apple.com"

// FillFromITunes fills genre, track total and disc and track number from the iTunes Search
// API when they are still empty, the old app's second enricher. A hit counts only when its
// artist and title match and its length is within 3 s; edition facts (totals, numbers) also
// need the exact album title, so "After Hours (Deluxe)" never sets the totals of "After Hours".
func FillFromITunes(ctx context.Context, c *http.Client, t *Track) bool {
	if t.Podcast != nil || t.Title == "" || t.Artist == "" || (len(t.Genres) > 0 && t.TrackTotal > 0 && t.DiscNumber > 0 && t.TrackNumber > 0) {
		return false
	}
	if c == nil {
		c = newClient()
	}
	var v struct {
		Results []struct {
			ArtistName, TrackName, CollectionName, PrimaryGenreName string
			TrackCount, DiscNumber, TrackNumber, TrackTimeMillis   int
		} `json:"results"`
	}
	q := url.Values{"term": {t.Artist + " " + t.Title}, "entity": {"song"}, "limit": {"15"}}
	if err := getJSON(ctx, c, itunesSearchBase+"/search?"+q.Encode(), nil, &v); err != nil {
		return false
	}
	changed, edition := false, false
	for _, r := range v.Results {
		if albumKey(r.TrackName) != albumKey(t.Title) || !strings.Contains(strings.ToLower(r.ArtistName), strings.ToLower(t.Artist)) {
			continue
		}
		if t.DurationMs > 0 && r.TrackTimeMillis > 0 && abs(r.TrackTimeMillis-t.DurationMs) > 3000 {
			continue
		}
		if len(t.Genres) == 0 && r.PrimaryGenreName != "" {
			t.Genres, changed = []string{r.PrimaryGenreName}, true
		}
		if !edition && t.Album != "" && strings.EqualFold(strings.TrimSpace(r.CollectionName), strings.TrimSpace(t.Album)) {
			edition = true
			for _, f := range []struct {
				dst *int
				v   int
			}{{&t.TrackTotal, r.TrackCount}, {&t.DiscNumber, r.DiscNumber}, {&t.TrackNumber, r.TrackNumber}} {
				if *f.dst == 0 && f.v > 0 {
					*f.dst, changed = f.v, true
				}
			}
		}
	}
	return changed
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
