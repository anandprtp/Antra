package meta

import (
	"errors"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

var deezerBase = "https://api.deezer.com"

var (
	deezerPath = regexp.MustCompile(`^(?:/[a-z]{2})?/track/([0-9]{1,20})/?$`)
	isrcRe     = regexp.MustCompile(`^[A-Za-z0-9]{12}$`)
)

// ParseDeezerTrackLink returns the track id of a deezer.com track link.
func ParseDeezerTrackLink(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", false
	}
	if h := strings.ToLower(u.Hostname()); h != "deezer.com" && h != "www.deezer.com" {
		return "", false
	}
	m := deezerPath.FindStringSubmatch(u.Path)
	if m == nil {
		return "", false
	}
	return m[1], true
}

type deezerArtist struct {
	Name      string `json:"name"`
	Role      string `json:"role"`
	PictureXL string `json:"picture_xl"`
}

type deezerCovers struct {
	XL, Big, Medium, Small string
}

func (c deezerCovers) best() string {
	for _, u := range []string{c.XL, c.Big, c.Medium, c.Small} {
		if u = httpsOnly(u); u != "" {
			return u
		}
	}
	return ""
}

type deezerErr struct {
	Message string `json:"message"`
	Code    int    `json:"code"`
}

// Deezer answers its errors with HTTP 200 and an error body; these two codes matter to callers.
var (
	ErrDeezerQuota    = errors.New("deezer: quota limit exceeded") // code 4: per-IP quota, try again in a few seconds
	ErrDeezerNotFound = errors.New("deezer: no data")              // code 800: nothing under that id or ISRC
)

type deezerTrack struct {
	ID            json.Number    `json:"id"`
	Title         string         `json:"title"`
	TitleVersion  string         `json:"title_version"`
	ISRC          string         `json:"isrc"`
	Explicit      *bool          `json:"explicit_lyrics"`
	Duration      int            `json:"duration"`
	TrackPosition int            `json:"track_position"`
	DiskNumber    int            `json:"disk_number"`
	ReleaseDate   string         `json:"release_date"`
	Preview       string         `json:"preview"`
	Artist        deezerArtist   `json:"artist"`
	Contributors  []deezerArtist `json:"contributors"`
	Album         struct {
		ID          json.Number  `json:"id"`
		Title       string       `json:"title"`
		ReleaseDate string       `json:"release_date"`
		Artist      deezerArtist `json:"artist"`
		CoverXL     string       `json:"cover_xl"`
		CoverBig    string       `json:"cover_big"`
		CoverMedium string       `json:"cover_medium"`
		CoverSmall  string       `json:"cover_small"`
	} `json:"album"`
	Error *deezerErr `json:"error"`
}

type deezerPage struct {
	Data  []deezerTrack `json:"data"`
	Total int           `json:"total"`
	Error *deezerErr    `json:"error"`
}

type deezerAlbum struct {
	Title       string       `json:"title"`
	ReleaseDate string       `json:"release_date"`
	NbTracks    int          `json:"nb_tracks"`
	UPC         string       `json:"upc"`
	Label       string       `json:"label"`
	Genres      struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	} `json:"genres"`
	Artist      deezerArtist `json:"artist"`
	CoverXL     string       `json:"cover_xl"`
	CoverBig    string       `json:"cover_big"`
	CoverMedium string       `json:"cover_medium"`
	CoverSmall  string       `json:"cover_small"`
	Tracks      struct {
		Data []deezerTrack `json:"data"`
	} `json:"tracks"`
	Error *deezerErr `json:"error"`
}

type deezerPlaylist struct {
	Title      string       `json:"title"`
	NbTracks   int          `json:"nb_tracks"`
	Creator    deezerArtist `json:"creator"`
	PictureXL  string       `json:"picture_xl"`
	PictureBig string       `json:"picture_big"`
	PictureMed string       `json:"picture_medium"`
	PictureSm  string       `json:"picture_small"`
	Tracks     struct {
		Data []deezerTrack `json:"data"`
	} `json:"tracks"`
	Error *deezerErr `json:"error"`
}

// Deezer loads tracks, albums and playlists from Deezer's public API (no key).
type Deezer struct {
	HTTP *http.Client
	Base string // empty = the real API
}

func (d Deezer) get(ctx context.Context, path string, v any) error {
	c, base := d.HTTP, d.Base
	if c == nil {
		c = newClient()
	}
	if base == "" {
		base = deezerBase
	}
	// api.deezer.com localises names by the caller's IP (from Finland artist 5080
	// "Various Artists" comes back "Eri esittäjiä"); this header pins English.
	if err := getJSON(ctx, c, base+path, http.Header{"Accept-Language": {"en"}}, v); err != nil {
		return fmt.Errorf("deezer: %w", err)
	}
	return nil
}

func deezerFail(e *deezerErr) error {
	if e == nil {
		return nil
	}
	switch e.Code {
	case 4:
		return ErrDeezerQuota
	case 800:
		return ErrDeezerNotFound
	}
	return fmt.Errorf("deezer: %s", e.Message)
}

// Load implements Loader.
func (d Deezer) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := d.load(ctx, l)
	return stampRelease(r, string(l.Kind)), err
}

func (d Deezer) load(ctx context.Context, l links.Link) (Release, error) {
	id := url.PathEscape(l.ID)
	switch l.Kind {
	case links.Track:
		var t deezerTrack
		if err := d.get(ctx, "/track/"+id, &t); err != nil {
			return Release{}, err
		}
		if err := deezerFail(t.Error); err != nil {
			return Release{}, err
		}
		if t.Title == "" {
			return Release{}, fmt.Errorf("deezer: no track in answer")
		}
		tr := deezerToTrack(t, deezerAlbumCtx{})
		return Release{Service: links.Deezer, Kind: links.Track, Title: tr.Title, Artist: tr.Artist,
			ArtURL: tr.ArtURL, Date: tr.ReleaseDate, Tracks: []Track{tr}}, nil
	case links.Album:
		return d.loadAlbum(ctx, id)
	case links.Playlist:
		return d.loadPlaylist(ctx, id)
	}
	return Release{}, fmt.Errorf("deezer: unsupported link kind %q", l.Kind)
}

// deezerAlbumCtx carries what paged album items do not repeat.
type deezerAlbumCtx struct {
	title, artist, date, art, id, upc, label string
	genres                                   []string
	total                                    int
}

func (d Deezer) loadAlbum(ctx context.Context, id string) (Release, error) {
	var a deezerAlbum
	if err := d.get(ctx, "/album/"+id, &a); err != nil {
		return Release{}, err
	}
	if err := deezerFail(a.Error); err != nil {
		return Release{}, err
	}
	// The embedded list holds 25 tracks, sets no next link, and lacks ISRC,
	// position and disc (BUG-DZ-1). The paged endpoint has all three.
	items, trunc, note := d.walk(ctx, "album", id, a.NbTracks)
	if len(items) < len(a.Tracks.Data) {
		items = a.Tracks.Data
		if !trunc {
			trunc, note = true, "track list could not be read in full"
		}
	}
	ac := deezerAlbumCtx{title: a.Title, artist: a.Artist.Name, date: a.ReleaseDate,
		art: deezerCovers{a.CoverXL, a.CoverBig, a.CoverMedium, a.CoverSmall}.best(),
		id: id, upc: a.UPC, label: a.Label, total: a.NbTracks}
	for _, g := range a.Genres.Data {
		if g.Name != "" {
			ac.genres = append(ac.genres, g.Name)
		}
	}
	r := Release{Service: links.Deezer, Kind: links.Album, Title: a.Title, Artist: a.Artist.Name,
		ArtURL: ac.art, Date: a.ReleaseDate, Truncated: trunc, Note: note}
	for _, it := range items {
		r.Tracks = append(r.Tracks, deezerToTrack(it, ac))
	}
	return r, nil
}

func (d Deezer) loadPlaylist(ctx context.Context, id string) (Release, error) {
	var p deezerPlaylist
	if err := d.get(ctx, "/playlist/"+id, &p); err != nil {
		return Release{}, err
	}
	if err := deezerFail(p.Error); err != nil {
		return Release{}, err
	}
	items := p.Tracks.Data
	r := Release{Service: links.Deezer, Kind: links.Playlist, Title: p.Title, Artist: p.Creator.Name,
		ArtURL: deezerCovers{p.PictureXL, p.PictureBig, p.PictureMed, p.PictureSm}.best()}
	// A playlist embeds at most 400 tracks and sets no next link: walk it
	// only when it is known to be longer.
	if p.NbTracks > len(items) {
		walked, trunc, note := d.walk(ctx, "playlist", id, p.NbTracks)
		if len(walked) >= len(items) {
			items, r.Truncated, r.Note = walked, trunc, note
		} else if trunc {
			r.Truncated, r.Note = true, note // walk failed; embedded list kept
		}
		if len(items) < p.NbTracks && !r.Truncated {
			r.Truncated, r.Note = true, fmt.Sprintf("got %d of %d tracks", len(items), p.NbTracks)
		}
	}
	if len(items) > maxTracks {
		items, r.Truncated, r.Note = items[:maxTracks], true, "limited to 5000 tracks"
	}
	for _, it := range items {
		r.Tracks = append(r.Tracks, deezerToTrack(it, deezerAlbumCtx{}))
	}
	return r, nil
}

// walk pages /{kind}/{id}/tracks. It advances by the items received and stops
// at the reported total, an empty page, a page whose first track repeats the
// previous page's (a server ignoring index), or a cap.
func (d Deezer) walk(ctx context.Context, kind, id string, total int) (items []deezerTrack, truncated bool, note string) {
	var prevFirst string
	for page := 0; ; page++ {
		if page == maxPages {
			return items, true, "stopped at 200 pages"
		}
		var p deezerPage
		err := d.get(ctx, fmt.Sprintf("/%s/%s/tracks?limit=100&index=%d", kind, id, len(items)), &p)
		if err == nil {
			err = deezerFail(p.Error)
		}
		if err != nil {
			return items, true, "stopped early: " + err.Error()
		}
		if len(p.Data) == 0 {
			break
		}
		first := p.Data[0].ID.String()
		if first == prevFirst {
			break
		}
		prevFirst = first
		items = append(items, p.Data...)
		if len(items) >= maxTracks {
			if len(items) > maxTracks || total > maxTracks || total == 0 {
				return items[:maxTracks], true, "limited to 5000 tracks"
			}
			return items, false, ""
		}
		if p.Total > 0 {
			total = p.Total
		}
		if total > 0 && len(items) >= total {
			break
		}
	}
	if total > 0 && len(items) < total {
		return items, true, fmt.Sprintf("got %d of %d tracks", len(items), total)
	}
	return items, false, ""
}

func deezerToTrack(d deezerTrack, ac deezerAlbumCtx) Track {
	t := Track{
		Title: d.Title, Version: d.TitleVersion, Artist: d.Artist.Name,
		Album: d.Album.Title, DurationMs: d.Duration * 1000,
		TrackNumber: d.TrackPosition, DiscNumber: d.DiskNumber,
		DeezerID: d.ID.String(), Explicit: d.Explicit,
		PreviewURL: httpsOnly(d.Preview), Source: "deezer",
	}
	for _, c := range d.Contributors {
		if c.Name != "" {
			t.Artists = append(t.Artists, c.Name)
		}
	}
	if len(t.Artists) == 0 && t.Artist != "" {
		t.Artists = []string{t.Artist}
	}
	if t.Artist == "" && len(t.Artists) > 0 {
		t.Artist = t.Artists[0]
	}
	t.ArtistImageURL = httpsOnly(d.Artist.PictureXL)
	t.AlbumArtist = d.Album.Artist.Name
	t.AlbumID = d.Album.ID.String()
	t.ArtURL = deezerCovers{d.Album.CoverXL, d.Album.CoverBig, d.Album.CoverMedium, d.Album.CoverSmall}.best()
	t.ReleaseDate = d.Album.ReleaseDate
	if t.ReleaseDate == "" {
		t.ReleaseDate = d.ReleaseDate
	}
	// Paged album items carry no album object: take it from the album.
	if ac.title != "" {
		t.Album = ac.title
		if ac.artist != "" {
			t.AlbumArtist = ac.artist
		}
		if ac.art != "" {
			t.ArtURL = ac.art
		}
		if ac.date != "" {
			t.ReleaseDate = ac.date
		}
		t.AlbumID, t.UPC, t.Label, t.Genres, t.TrackTotal = ac.id, ac.upc, ac.label, ac.genres, ac.total
	}
	if t.AlbumArtist == "" {
		t.AlbumArtist = t.Artist
	}
	if isrcRe.MatchString(d.ISRC) {
		t.ISRC = strings.ToUpper(d.ISRC)
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	return t
}

// FetchDeezerTrack reads a track from Deezer's public API (no key).
func FetchDeezerTrack(ctx context.Context, id string) (Track, error) {
	r, err := Deezer{}.Load(ctx, links.Link{Service: links.Deezer, Kind: links.Track, ID: id})
	if err != nil {
		return Track{}, err
	}
	return r.Tracks[0], nil
}

// SearchTracks runs Deezer's public track search. Hits carry no ISRC.
func (d Deezer) SearchTracks(ctx context.Context, q string) ([]Track, error) {
	var p deezerPage
	if err := d.get(ctx, "/search?limit=10&q="+url.QueryEscape(q), &p); err != nil {
		return nil, err
	}
	if err := deezerFail(p.Error); err != nil {
		return nil, err
	}
	out := make([]Track, 0, len(p.Data))
	for _, it := range p.Data {
		out = append(out, deezerToTrack(it, deezerAlbumCtx{}))
	}
	return out, nil
}

// TrackByRef reads one Deezer track by its id, or by "isrc:<ISRC>".
func (d Deezer) TrackByRef(ctx context.Context, ref string) (Track, error) {
	var t deezerTrack
	if err := d.get(ctx, "/track/"+url.PathEscape(ref), &t); err != nil {
		return Track{}, err
	}
	if err := deezerFail(t.Error); err != nil {
		return Track{}, err
	}
	if t.Title == "" {
		return Track{}, fmt.Errorf("deezer: no track in answer")
	}
	return deezerToTrack(t, deezerAlbumCtx{}), nil
}
