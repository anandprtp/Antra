// Package podcast loads podcast episodes (Apple Podcasts and Spotify links) and downloads them:
// public RSS first, the user's Spotify account second (C7-R6). It never uses the gateway.
package podcast

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	jsonenc "encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	maxEpisodes   = 500
	maxJSON       = 8 << 20
	maxRSS        = 16 << 20
	maxImage      = 15 << 20
	lookupTimeout = 15 * time.Second
	itunesBase    = "https://itunes.apple.com"
	spclientBase  = "https://gue1-spclient.spotify.com"
)

// ErrNeedsSpotify: no public feed carries the episode and no sp_dc is connected.
var ErrNeedsSpotify = errors.New("This episode needs your Spotify account (My Library → Connect)")

// Deps are the clients Load and Download use. Empty fields mean the real thing.
type Deps struct {
	Spotify *meta.Spotify      // anonymous
	User    *meta.Spotify      // the user's sp_dc instance; nil when not connected
	HTTP    *http.Client       // iTunes lookups and the user's spclient calls; nil = meta.Client()
	Media   *http.Client       // feeds, enclosures, art, the Spotify CDN; nil = the direct media client
	Check   func(string) error // URLs from a third-party answer; nil = the direct media guard

	ITunes, SPClient string // base URLs (tests)
}

func (d Deps) http() *http.Client {
	if d.HTTP != nil {
		return d.HTTP
	}
	return meta.Client()
}

func (d Deps) media() *http.Client {
	if d.Media != nil {
		return d.Media
	}
	return direct.MediaClient()
}

func (d Deps) check(u string) error {
	if d.Check != nil {
		return d.Check(u)
	}
	return direct.CheckMediaURL(u)
}

func or(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

// episode is one item before it becomes a Track.
type episode struct {
	title, guid, date, audio, art string
	durMs                         int
}

// Load turns a show or episode link into a release of kind "podcast", one track per episode.
func Load(ctx context.Context, l links.Link, d Deps) (meta.Release, error) {
	var (
		r   meta.Release
		err error
	)
	switch {
	case l.Service == links.Apple && l.Kind == links.Show:
		r, err = d.appleShow(ctx, l.ID, "")
	case l.Service == links.Apple && l.Kind == links.Episode:
		r, err = d.appleShow(ctx, l.Parent, l.ID)
	case l.Service == links.Spotify && l.Kind == links.Episode:
		r, err = d.spotifyEpisode(ctx, l.ID)
	case l.Service == links.Spotify && l.Kind == links.Show:
		r, err = d.spotifyShow(ctx, l.ID)
	default:
		return r, errors.New("this podcast link is not supported")
	}
	if err != nil {
		return meta.Release{}, err
	}
	r.Service, r.Kind, r.Link = l.Service, "podcast", l.Raw
	var b [4]byte
	rand.Read(b[:])
	for i := range r.Tracks {
		r.Tracks[i].RowID = fmt.Sprintf("p%d-%s", i, hex.EncodeToString(b[:]))
		r.Tracks[i].Kind = "podcast"
		r.Tracks[i].Source = string(l.Service)
	}
	return r, nil
}

func toTrack(e episode, show, pub, showArt string) meta.Track {
	t := meta.Track{Title: e.title, Artist: pub, Album: show, AlbumArtist: pub, ReleaseDate: e.date, DurationMs: e.durMs,
		ArtURL: httpsOnly(or(e.art, showArt)), Podcast: &meta.Episode{AudioURL: e.audio, GUID: e.guid, ShowName: show, Publisher: pub}}
	if pub != "" {
		t.Artists = []string{pub}
	}
	if len(e.date) >= 4 {
		t.Year, _ = strconv.Atoi(e.date[:4])
	}
	return t
}

func httpsOnly(u string) string {
	if strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}

// upgrade turns a leading http:// into https:// (feeds and enclosures are often plain http).
func upgrade(u string) string {
	if strings.HasPrefix(u, "http://") {
		return "https://" + u[len("http://"):]
	}
	return u
}

// getJSON GETs u with a 15 s deadline and an 8 MiB cap.
func getJSON(ctx context.Context, c *http.Client, u string, hdr http.Header, out any) error {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return jsonenc.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(out)
}

// --- Apple Podcasts (iTunes lookup -> feed) ---

type itItem struct {
	Kind, CollectionName, ArtistName, FeedURL, ArtworkURL600 string
	TrackID                                                  int64
	TrackName, EpisodeGUID, EpisodeURL, ReleaseDate          string
	TrackTimeMillis                                          int
}

func (d Deps) itunes(ctx context.Context, path string, q url.Values) ([]itItem, error) {
	var v struct{ Results []itItem }
	if err := getJSON(ctx, d.http(), or(d.ITunes, itunesBase)+path+"?"+q.Encode(), nil, &v); err != nil {
		return nil, fmt.Errorf("iTunes: %w", err)
	}
	return v.Results, nil
}

// appleShow loads a show (epID "") or the one episode epID (the ?i= id) of show showID.
func (d Deps) appleShow(ctx context.Context, showID, epID string) (meta.Release, error) {
	res, err := d.itunes(ctx, "/lookup", url.Values{"id": {showID}, "entity": {"podcastEpisode"}, "limit": {"200"}})
	if err != nil {
		return meta.Release{}, err
	}
	var show *itItem
	var it *itItem
	for i := range res {
		switch {
		case res[i].Kind == "podcast" && show == nil:
			show = &res[i]
		case epID != "" && strconv.FormatInt(res[i].TrackID, 10) == epID:
			it = &res[i]
		}
	}
	if show == nil {
		return meta.Release{}, errors.New("Apple Podcasts does not know this show")
	}
	r := meta.Release{Title: show.CollectionName, Artist: show.ArtistName, ArtURL: httpsOnly(show.ArtworkURL600)}
	eps, ferr := d.feed(ctx, show.FeedURL)
	if epID == "" {
		if ferr != nil {
			return r, ferr
		}
		if len(eps) > maxEpisodes {
			eps, r.Truncated, r.Note = eps[:maxEpisodes], true, fmt.Sprintf("Only the newest %d episodes are listed.", maxEpisodes)
		}
		for _, e := range eps {
			r.Tracks = append(r.Tracks, toTrack(e, r.Title, r.Artist, r.ArtURL))
		}
		return r, nil
	}
	var hit *episode
	for i := range eps { // by GUID, then the id as a path part of the GUID, then title + date
		e := &eps[i]
		switch {
		case it != nil && it.EpisodeGUID != "" && e.guid == it.EpisodeGUID:
		case containsPart(e.guid, epID):
		case it != nil && fold(e.title) == fold(it.TrackName) && sameDay(e.date, day(it.ReleaseDate)):
		default:
			continue
		}
		hit = e
		break
	}
	if hit == nil && it != nil && it.EpisodeURL != "" {
		hit = &episode{title: it.TrackName, guid: it.EpisodeGUID, date: day(it.ReleaseDate), audio: upgrade(it.EpisodeURL), durMs: it.TrackTimeMillis}
	}
	if hit == nil {
		if ferr != nil {
			return r, ferr
		}
		return r, errors.New("this episode is not in the show's feed")
	}
	r.Tracks = []meta.Track{toTrack(*hit, r.Title, r.Artist, r.ArtURL)}
	return r, nil
}

func containsPart(guid, id string) bool {
	for _, p := range strings.Split(strings.TrimRight(guid, "/"), "/") {
		if p == id {
			return true
		}
	}
	return false
}

func day(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// fold is the case- and space-folded form names are compared in.
func fold(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// sameDay: two YYYY-MM-DD dates at most one day apart; an unknown date never matches.
func sameDay(a, b string) bool {
	ta, e1 := time.Parse("2006-01-02", a)
	tb, e2 := time.Parse("2006-01-02", b)
	if e1 != nil || e2 != nil {
		return false
	}
	d := ta.Sub(tb)
	return d <= 24*time.Hour && d >= -24*time.Hour
}

// match finds the feed item for a Spotify episode: folded title, date within a day,
// and duration within 5 % when both are known (C7-R6).
func match(eps []episode, title, date string, durMs int) *episode {
	for i := range eps {
		e := &eps[i]
		if fold(e.title) != fold(title) || !sameDay(e.date, date) {
			continue
		}
		if durMs > 0 && e.durMs > 0 {
			diff := float64(e.durMs - durMs)
			if diff < 0 {
				diff = -diff
			}
			if diff > 0.05*float64(durMs) {
				continue
			}
		}
		return e
	}
	return nil
}

// maxTwinFeeds caps how many same-named shows are loaded when the publisher is unknown (ruling T7-B).
const maxTwinFeeds = 3

// feedFor returns the candidate public feeds of a Spotify show: iTunes shows whose folded
// name matches and, when Spotify gives a publisher, whose publisher matches too. Without a
// publisher at most maxTwinFeeds same-named shows are loaded (more: none). The caller uses a
// feed only when exactly one candidate holds an episode passing match() (rulings T7-A, T7-B).
// A feed that fails to load makes the set unusable (it could have held the episode too).
func (d Deps) feedFor(ctx context.Context, show, pub string) ([][]episode, error) {
	if fold(show) == "" {
		return nil, nil
	}
	res, err := d.itunes(ctx, "/search", url.Values{"media": {"podcast"}, "entity": {"podcast"}, "term": {show}, "limit": {"25"}})
	if err != nil {
		return nil, err
	}
	var hits []itItem
	for _, it := range res {
		if it.FeedURL != "" && fold(it.CollectionName) == fold(show) && (fold(pub) == "" || fold(it.ArtistName) == fold(pub)) {
			hits = append(hits, it)
		}
	}
	if len(hits) > maxTwinFeeds {
		return nil, nil
	}
	var feeds [][]episode
	for _, it := range hits {
		eps, err := d.feed(ctx, it.FeedURL)
		if err != nil {
			return nil, err
		}
		feeds = append(feeds, eps)
	}
	return feeds, nil
}

// matchOne is match() across candidate feeds: the hit only when exactly one feed has one.
func matchOne(feeds [][]episode, title, date string, durMs int) *episode {
	var hit *episode
	for _, eps := range feeds {
		if h := match(eps, title, date, durMs); h != nil {
			if hit != nil {
				return nil
			}
			hit = h
		}
	}
	return hit
}
