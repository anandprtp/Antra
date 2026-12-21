package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

var (
	qobuzBase = "https://www.qobuz.com/api.json/0.2"
	qobuzWeb  = "https://open.qobuz.com"

	qobuzScriptRe = regexp.MustCompile(`<script[^>]+src="([^"]+/js/[^"]+\.js)"`)
	qobuzAppIDRe  = regexp.MustCompile(`app_id:"(\d{9})",app_secret:"`)
	qobuzTrackID  = regexp.MustCompile(`^[0-9]{1,20}$`)
	tidalTrackID  = qobuzTrackID // both are plain numeric track ids
)

const qobuzAppIDTTL = 6 * time.Hour

// The web app_id rotates rarely; keep it per web origin so one load does not
// refetch the 1 MB bundle for every page.
var qobuzIDs = struct {
	sync.Mutex
	m map[string]qobuzID
}{m: map[string]qobuzID{}}

type qobuzID struct {
	id string
	at time.Time
}

type qobuzImage struct {
	Large, Extralarge, Small string
}

func (i qobuzImage) best() string {
	for _, u := range []string{i.Extralarge, i.Large, i.Small} {
		if u = httpsOnly(u); u != "" {
			return u
		}
	}
	return ""
}

// looseID reads an id that is a string on albums and a number on playlists.
type looseID string

func (l *looseID) UnmarshalJSON(b []byte) error {
	*l = looseID(strings.Trim(string(b), `"`))
	return nil
}

type qobuzAlbum struct {
	Title               string                `json:"title"`
	Version             string                `json:"version"`
	Artist              struct{ Name string } `json:"artist"`
	Image               qobuzImage            `json:"image"`
	ReleaseDateOriginal string                `json:"release_date_original"`
	ID                  looseID               `json:"id"`
	UPC                 string                `json:"upc"`
	Label               struct{ Name string } `json:"label"`
	Genre               struct{ Name string } `json:"genre"`
	TracksCount         int                   `json:"tracks_count"`
	MediaCount          int                   `json:"media_count"`
}

type qobuzTrack struct {
	ID                  json.Number           `json:"id"`
	Title               string                `json:"title"`
	Version             string                `json:"version"`
	ISRC                string                `json:"isrc"`
	Duration            int                   `json:"duration"`
	TrackNumber         int                   `json:"track_number"`
	MediaNumber         int                   `json:"media_number"`
	ParentalWarning     *bool                 `json:"parental_warning"`
	ReleaseDateOriginal string                `json:"release_date_original"`
	Performer           struct{ Name string } `json:"performer"`
	Album               *qobuzAlbum           `json:"album"`
}

type qobuzTracks struct {
	Items []qobuzTrack `json:"items"`
	Total int          `json:"total"`
}

type qobuzRelease struct {
	qobuzAlbum
	Name        string                `json:"name"` // playlists
	Owner       struct{ Name string } `json:"owner"`
	Images300   []string              `json:"images300"`
	TracksCount int                   `json:"tracks_count"`
	Tracks      qobuzTracks           `json:"tracks"`
}

// Qobuz loads Qobuz links from the public catalogue, sending the web player's
// app_id and never a user token. Web is the origin the app_id is read from.
type Qobuz struct {
	HTTP *http.Client
	Base string // empty = the real API
	Web  string // empty = open.qobuz.com
	// Lane is the free gateway's /go/v1/free/qobuz fetch, tried when Qobuz's public API refuses (it answers 404 from
	// some countries, e.g. India): the gateway's Qobuz mirror walks its accounts' regions, as v2 did. Nil = none.
	Lane func(ctx context.Context, kind, id string) ([]byte, error)
}

func (q Qobuz) client() *http.Client {
	if q.HTTP != nil {
		return q.HTTP
	}
	return newClient()
}

func (q Qobuz) web() string {
	if q.Web != "" {
		return strings.TrimRight(q.Web, "/")
	}
	return qobuzWeb
}

// appID returns the cached web app_id, scraping it from the web bundle when
// there is none (or force is set).
func (q Qobuz) appID(ctx context.Context, force bool) (string, error) {
	web := q.web()
	qobuzIDs.Lock()
	c, ok := qobuzIDs.m[web]
	qobuzIDs.Unlock()
	if ok && !force && time.Since(c.at) < qobuzAppIDTTL {
		return c.id, nil
	}
	// fetched outside the lock; a duplicate concurrent fetch is harmless
	id, err := q.scrapeAppID(ctx, web)
	if err != nil {
		return "", err
	}
	qobuzIDs.Lock()
	qobuzIDs.m[web] = qobuzID{id, time.Now()}
	qobuzIDs.Unlock()
	return id, nil
}

func (q Qobuz) scrapeAppID(ctx context.Context, web string) (string, error) {
	status, shell, err := fetch(ctx, q.client(), http.MethodGet, web+"/track/1", nil, nil)
	if err != nil {
		return "", fmt.Errorf("qobuz: %w", err)
	}
	if status < 200 || status > 299 {
		return "", statusErr("qobuz", status)
	}
	m := qobuzScriptRe.FindSubmatch(shell)
	if m == nil {
		return "", fmt.Errorf("qobuz: web page has no script bundle")
	}
	base, err := url.Parse(web + "/track/1")
	if err != nil {
		return "", fmt.Errorf("qobuz: %w", err)
	}
	ref, err := base.Parse(string(m[1]))
	if err != nil || ref.Host != base.Host || ref.Scheme != base.Scheme { // same origin only
		return "", fmt.Errorf("qobuz: unexpected script bundle location")
	}
	status, js, err := fetch(ctx, q.client(), http.MethodGet, ref.String(), nil, nil)
	if err != nil {
		return "", fmt.Errorf("qobuz: %w", err)
	}
	if status < 200 || status > 299 {
		return "", statusErr("qobuz", status)
	}
	id := qobuzAppIDRe.FindSubmatch(js)
	if id == nil {
		return "", fmt.Errorf("qobuz: app_id not found in the web bundle")
	}
	return string(id[1]), nil
}

func (q Qobuz) get(ctx context.Context, path string, v any) error {
	base := q.Base
	if base == "" {
		base = qobuzBase
	}
	for attempt := 0; ; attempt++ {
		id, err := q.appID(ctx, attempt > 0)
		if err != nil {
			return err
		}
		status, b, err := fetch(ctx, q.client(), http.MethodGet, base+path, http.Header{"X-App-Id": {id}}, nil)
		if err != nil {
			return fmt.Errorf("qobuz: %w", err)
		}
		if (status == 401 || status == 403) && attempt == 0 {
			continue // the app_id may have rotated: refetch it once
		}
		if status < 200 || status > 299 {
			return statusErr("qobuz", status)
		}
		if err := json.Unmarshal(b, v); err != nil {
			return fmt.Errorf("qobuz: unreadable answer: %w", err)
		}
		return nil
	}
}

// Load implements Loader.
func (q Qobuz) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := q.load(ctx, l)
	if err != nil && q.Lane != nil && ctx.Err() == nil {
		if b, lerr := q.Lane(ctx, string(l.Kind), l.ID); lerr == nil {
			if lr, perr := parseLane(b, links.Qobuz, l); perr == nil {
				r, err = lr, nil
			}
		}
	}
	return stampRelease(r, string(l.Kind)), err
}

func (q Qobuz) load(ctx context.Context, l links.Link) (Release, error) {
	id := url.QueryEscape(l.ID)
	switch l.Kind {
	case links.Track:
		var t qobuzTrack
		if err := q.get(ctx, "/track/get?track_id="+id, &t); err != nil {
			return Release{}, err
		}
		if t.Title == "" {
			return Release{}, fmt.Errorf("qobuz: no track in answer")
		}
		tr := qobuzToTrack(t, nil)
		return Release{Service: links.Qobuz, Kind: links.Track, Title: tr.Title, Artist: tr.Artist,
			ArtURL: tr.ArtURL, Date: tr.ReleaseDate, Tracks: []Track{tr}}, nil
	case links.Album:
		return q.loadList(ctx, links.Album, "/album/get?album_id="+id)
	case links.Playlist:
		return q.loadList(ctx, links.Playlist, "/playlist/get?extra=tracks&playlist_id="+id)
	}
	return Release{}, fmt.Errorf("qobuz: unsupported link kind %q", l.Kind)
}

// loadList walks album/get or playlist/get, which both page their tracks by
// offset. The head comes from the first page.
func (q Qobuz) loadList(ctx context.Context, kind links.Kind, path string) (Release, error) {
	var head *qobuzRelease
	items, trunc, note := walkPages(func(off int) ([]qobuzTrack, int, error) {
		var p qobuzRelease
		if err := q.get(ctx, fmt.Sprintf("%s&limit=100&offset=%d", path, off), &p); err != nil {
			return nil, 0, err
		}
		if off == 0 {
			head = &p
		}
		total := p.Tracks.Total
		if total == 0 {
			total = p.TracksCount
		}
		return p.Tracks.Items, total, nil
	}, func(t qobuzTrack) string { return t.ID.String() })
	if head == nil {
		if trunc && strings.HasPrefix(note, "stopped early: ") {
			return Release{}, fmt.Errorf("%s", strings.TrimPrefix(note, "stopped early: "))
		}
		return Release{}, fmt.Errorf("qobuz: nothing in answer")
	}
	title, artist := head.Title, head.Artist.Name
	art := head.Image.best()
	if kind == links.Playlist {
		title, artist = head.Name, head.Owner.Name
		art = ""
		if len(head.Images300) > 0 {
			art = httpsOnly(head.Images300[0])
		}
	} else if title == "" {
		return Release{}, fmt.Errorf("qobuz: no album in answer")
	}
	r := Release{Service: links.Qobuz, Kind: kind, Title: title, Artist: artist, ArtURL: art,
		Date: head.ReleaseDateOriginal, Truncated: trunc, Note: note}
	for _, it := range items {
		var ah *qobuzAlbum
		if kind == links.Album {
			ah = &head.qobuzAlbum
		}
		r.Tracks = append(r.Tracks, qobuzToTrack(it, ah))
	}
	return r, nil
}

// qobuzToTrack maps one track. Album tracks carry no album object: the album
// head fills it. Qobuz keeps "(Live ...)", "(Edit)" in a separate version
// field (QZ-VER-1); it stays in Version.
func qobuzToTrack(d qobuzTrack, head *qobuzAlbum) Track {
	alb := d.Album
	if alb == nil || alb.Title == "" {
		alb = head
	}
	t := Track{Title: d.Title, Artist: d.Performer.Name, DurationMs: d.Duration * 1000,
		TrackNumber: d.TrackNumber, DiscNumber: d.MediaNumber, Explicit: d.ParentalWarning,
		Source: "qobuz", ReleaseDate: datePart(d.ReleaseDateOriginal), QobuzID: d.ID.String()}
	if v := strings.TrimSpace(d.Version); v != "" && !versionInTitle(d.Title, v) {
		t.Version = v
	}
	if t.Artist != "" {
		t.Artists = []string{t.Artist}
	}
	if alb != nil {
		t.Album, t.AlbumArtist, t.ArtURL = alb.Title, alb.Artist.Name, alb.Image.best()
		t.AlbumID, t.UPC, t.Label = string(alb.ID), alb.UPC, alb.Label.Name
		t.TrackTotal, t.DiscTotal = alb.TracksCount, alb.MediaCount
		if alb.Genre.Name != "" {
			t.Genres = []string{alb.Genre.Name}
		}
		if t.ReleaseDate == "" {
			t.ReleaseDate = datePart(alb.ReleaseDateOriginal)
		}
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

// versionInTitle reports whether v already ends the title as a word or in
// brackets ("Song (Live)", "Song - Live"), so "Alive" does not swallow "Live".
func versionInTitle(title, v string) bool {
	t, v := strings.ToLower(strings.TrimSpace(title)), strings.ToLower(strings.TrimSpace(v))
	for _, suf := range []string{"(" + v + ")", "[" + v + "]", " " + v} {
		if strings.HasSuffix(t, suf) {
			return true
		}
	}
	return t == v
}
