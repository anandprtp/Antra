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
	scAPI = "https://api-v2.soundcloud.com"
	scWeb = "https://soundcloud.com"

	scScriptRe   = regexp.MustCompile(`<script[^>]+src="([^"]+\.js)"`)
	scClientIDRe = regexp.MustCompile(`client_id\s*:\s*"([A-Za-z0-9_-]{20,})"`)
)

const (
	scIDTTL     = 6 * time.Hour
	scBatch     = 50
	scMaxBundle = 12 // asset scripts read when looking for the client_id
)

// The web client_id rotates rarely; keep it per web origin.
var scIDs = struct {
	sync.Mutex
	m map[string]scID
}{m: map[string]scID{}}

type scID struct {
	id string
	at time.Time
}

type scUser struct {
	Username string `json:"username"`
}

type scTrack struct {
	ID           json.Number `json:"id"`
	Kind         string      `json:"kind"`
	Title        string      `json:"title"`
	Duration     int         `json:"duration"`
	FullDuration int         `json:"full_duration"`
	ArtworkURL   string      `json:"artwork_url"`
	ReleaseDate  string      `json:"release_date"`
	User         scUser      `json:"user"`
	Publisher    struct {
		Artist     string `json:"artist"`
		AlbumTitle string `json:"album_title"`
		ISRC       string `json:"isrc"`
		Explicit   *bool  `json:"explicit"`
	} `json:"publisher_metadata"`
}

type scResolved struct {
	scTrack
	TrackCount int       `json:"track_count"`
	Tracks     []scTrack `json:"tracks"`
}

// SoundCloud loads tracks and sets from the public api-v2, using the web
// player's client_id (read from its JS, cached). Base is the API origin, Web
// the site the client_id comes from; empty means the real ones.
type SoundCloud struct {
	HTTP *http.Client
	Base string
	Web  string
}

func (s SoundCloud) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return newClient()
}

func (s SoundCloud) web() string {
	if s.Web != "" {
		return strings.TrimRight(s.Web, "/")
	}
	return scWeb
}

func (s SoundCloud) clientID(ctx context.Context, force bool) (string, error) {
	web := s.web()
	scIDs.Lock()
	c, ok := scIDs.m[web]
	scIDs.Unlock()
	if ok && !force && time.Since(c.at) < scIDTTL {
		return c.id, nil
	}
	id, err := s.scrapeClientID(ctx, web)
	if err != nil {
		return "", err
	}
	scIDs.Lock()
	scIDs.m[web] = scID{id, time.Now()}
	scIDs.Unlock()
	return id, nil
}

func (s SoundCloud) scrapeClientID(ctx context.Context, web string) (string, error) {
	status, shell, err := fetch(ctx, s.client(), http.MethodGet, web+"/", nil, nil)
	if err != nil {
		return "", fmt.Errorf("soundcloud: %w", err)
	}
	if status < 200 || status > 299 {
		return "", statusErr("soundcloud", status)
	}
	if m := scClientIDRe.FindSubmatch(shell); m != nil {
		return string(m[1]), nil
	}
	base, err := url.Parse(web + "/")
	if err != nil {
		return "", fmt.Errorf("soundcloud: %w", err)
	}
	read := 0
	for _, m := range scScriptRe.FindAllSubmatch(shell, -1) {
		ref, err := base.Parse(string(m[1]))
		// the site's own origin or its CDN, over the same scheme, nothing else
		if err != nil || ref.Scheme != base.Scheme || !(ref.Host == base.Host || strings.HasSuffix(ref.Host, ".sndcdn.com")) {
			continue
		}
		if read++; read > scMaxBundle {
			break
		}
		st, js, err := fetch(ctx, s.client(), http.MethodGet, ref.String(), nil, nil)
		if err != nil || st < 200 || st > 299 {
			continue // one bad script does not hide the id in the next
		}
		if id := scClientIDRe.FindSubmatch(js); id != nil {
			return string(id[1]), nil
		}
	}
	return "", fmt.Errorf("soundcloud: client_id not found in the web player")
}

func (s SoundCloud) get(ctx context.Context, path string, q url.Values, v any) error {
	base := s.Base
	if base == "" {
		base = scAPI
	}
	for attempt := 0; ; attempt++ {
		id, err := s.clientID(ctx, attempt > 0)
		if err != nil {
			return err
		}
		q.Set("client_id", id)
		status, b, err := fetch(ctx, s.client(), http.MethodGet, base+path+"?"+q.Encode(), nil, nil)
		if err != nil {
			return fmt.Errorf("soundcloud: %w", err)
		}
		if (status == 401 || status == 403) && attempt == 0 {
			continue // the client_id may have rotated: read it again once
		}
		if status < 200 || status > 299 {
			return statusErr("soundcloud", status)
		}
		if err := json.Unmarshal(b, v); err != nil {
			return fmt.Errorf("soundcloud: unreadable answer: %w", err)
		}
		return nil
	}
}

// Load implements Loader.
func (s SoundCloud) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := s.load(ctx, l)
	return stampRelease(r, string(l.Kind)), err
}

func (s SoundCloud) load(ctx context.Context, l links.Link) (Release, error) {
	if l.Kind != links.Track && l.Kind != links.Playlist {
		return Release{}, fmt.Errorf("soundcloud: unsupported link kind %q", l.Kind)
	}
	var res scResolved
	if err := s.get(ctx, "/resolve", url.Values{"url": {scWeb + "/" + l.ID}}, &res); err != nil {
		return Release{}, err
	}
	if l.Kind == links.Track {
		if res.Kind != "track" || res.Title == "" {
			return Release{}, fmt.Errorf("soundcloud: that link is not a track")
		}
		t := scMakeTrack(res.scTrack, 0)
		return Release{Service: links.SoundCloud, Kind: links.Track, Title: t.Title, Artist: t.Artist,
			ArtURL: t.ArtURL, Date: t.ReleaseDate, Tracks: []Track{t}}, nil
	}
	if res.Kind != "playlist" {
		return Release{}, fmt.Errorf("soundcloud: that link is not a set")
	}
	full, trunc, note := s.hydrate(ctx, res.Tracks)
	r := Release{Service: links.SoundCloud, Kind: links.Playlist, Title: res.Title, Artist: res.User.Username,
		ArtURL: scArt(res.ArtworkURL), Date: datePart(res.ReleaseDate), Truncated: trunc, Note: note}
	for _, it := range full {
		if len(r.Tracks) == maxTracks {
			r.Truncated, r.Note = true, "limited to 5000 tracks"
			break
		}
		r.Tracks = append(r.Tracks, scMakeTrack(it, len(r.Tracks)+1)) // position counts kept tracks only
	}
	if len(r.Tracks) == 0 && !trunc {
		return Release{}, fmt.Errorf("soundcloud: the set has no playable tracks")
	}
	return r, nil
}

// hydrate fills the stub entries (id only) from tracks?ids= in batches of 50
// and keeps the set's order. A stub SoundCloud no longer knows is dropped; a
// batch that fails cuts the list and says so.
func (s SoundCloud) hydrate(ctx context.Context, in []scTrack) (out []scTrack, trunc bool, note string) {
	var stubs []string
	for _, t := range in {
		if t.Title == "" && t.ID.String() != "" {
			stubs = append(stubs, t.ID.String())
		}
	}
	got := map[string]scTrack{}
	failed := false
	for i := 0; i < len(stubs); i += scBatch {
		end := min(i+scBatch, len(stubs))
		var batch []scTrack
		if err := s.get(ctx, "/tracks", url.Values{"ids": {strings.Join(stubs[i:end], ",")}}, &batch); err != nil {
			failed, note = true, "some tracks could not be loaded: "+strings.TrimPrefix(err.Error(), "soundcloud: ")
			continue
		}
		for _, t := range batch {
			got[t.ID.String()] = t
		}
	}
	for _, t := range in {
		if t.Title == "" {
			t = got[t.ID.String()]
		}
		if t.Title != "" {
			out = append(out, t)
		}
	}
	return out, failed, note
}

func scArt(u string) string {
	return httpsOnly(strings.Replace(u, "-large.", "-t500x500.", 1))
}

func scMakeTrack(d scTrack, pos int) Track {
	artist := d.Publisher.Artist
	if artist == "" {
		artist = d.User.Username
	}
	dur := d.FullDuration
	if dur <= 0 {
		dur = d.Duration
	}
	t := Track{Title: d.Title, Artist: artist, Album: d.Publisher.AlbumTitle, AlbumArtist: artist, DurationMs: dur,
		TrackNumber: pos, Explicit: d.Publisher.Explicit, ArtURL: scArt(d.ArtworkURL), Source: "soundcloud",
		ReleaseDate: datePart(d.ReleaseDate)}
	if artist != "" {
		t.Artists = splitArtists(artist)
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	if isrcRe.MatchString(d.Publisher.ISRC) {
		t.ISRC = strings.ToUpper(d.Publisher.ISRC)
	}
	return t
}
