package mylib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/secrets"
)

const (
	appleAPI        = "https://api.music.apple.com"
	appleWeb        = "https://music.apple.com"
	applePlaylistPx = "apple-music://library/playlist/"
	appleUA         = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36"
	maxJSON         = 8 << 20
)

var (
	apAlgoNames  = regexp.MustCompile(`(?i)favorites mix|new music mix|chill mix|friends mix|replay|personal station|made for you|mix$|mix \d|station`)
	apPlaylistID = regexp.MustCompile(`^p\.[A-Za-z0-9._-]{1,128}$`)
	apArtistSep  = regexp.MustCompile(`(?i)\s*[,&]\s*|\s+(?:and|feat\.?|ft\.?)\s+`)
)

// credHosts: where a media-user-token may go (C7 Global Constraints).
var credHosts = []string{"api.music.apple.com", "amp-api.music.apple.com"}

type AppleLibrary struct {
	SongsCount int
	Playlists  []LibPlaylist
}

// Apple reads an Apple Music user's library. A.UserToken is the media-user-token;
// the Bearer is the public web token A scrapes, or DevToken (captured by the browser
// login) when Apple refuses the scraped one (C7-R5).
type Apple struct {
	A          *meta.Apple
	Storefront string
	DevToken   string
}

func (a Apple) base() string {
	if a.A.AMPBase != "" {
		return strings.TrimRight(a.A.AMPBase, "/")
	}
	return appleAPI
}

// client is the only client that carries the user token: other hosts are refused
// before dialling and no redirect may change scheme or host.
func (a Apple) client() *http.Client {
	base := a.A.HTTP
	if base == nil {
		base = meta.Client()
	}
	allowed := append([]string(nil), credHosts...)
	if a.A.AMPBase != "" {
		if u, err := neturl.Parse(a.A.AMPBase); err == nil && u.Host != "" {
			allowed = append(allowed, u.Scheme+"://"+u.Host)
		}
	}
	rt := base.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	c := *base
	c.Transport = secrets.HostGuard(rt, allowed...)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || req.URL.Scheme != via[0].URL.Scheme || req.URL.Host != via[0].URL.Host {
			return errors.New("apple library: redirect refused")
		}
		return nil
	}
	return &c
}

// resolve turns a path ("/songs"), Apple's absolute "next" path ("/v1/me/library/…") or a
// full URL into a URL on the API origin; anything on another origin is refused.
func (a Apple) resolve(ref string) (string, error) {
	base := a.base()
	switch {
	case strings.HasPrefix(ref, "/v1/"):
		return base + ref, nil
	case strings.HasPrefix(ref, "/"):
		return base + "/v1/me/library" + ref, nil
	}
	u, err := neturl.Parse(ref)
	b, _ := neturl.Parse(base)
	if err != nil || u.Scheme != b.Scheme || u.Host != b.Host || u.User != nil {
		return "", errors.New("apple library: link outside Apple Music refused")
	}
	return ref, nil
}

func (a Apple) bearers(ctx context.Context) []string {
	var out []string
	if tok, err := a.A.Token(ctx); err == nil && tok != "" {
		out = append(out, "Bearer "+tok)
	}
	if d := strings.TrimSpace(a.DevToken); d != "" {
		if !strings.HasPrefix(d, "Bearer ") {
			d = "Bearer " + d
		}
		out = append(out, d)
	}
	return out
}

type apAnswer struct {
	status int
	body   []byte
}

func (a Apple) do(ctx context.Context, u, bearer string) (apAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return apAnswer{}, err
	}
	req.Header = http.Header{"Authorization": {bearer}, "Music-User-Token": {a.A.UserToken}, "Origin": {appleWeb},
		"Referer": {appleWeb + "/"}, "Accept": {"application/json"}, "User-Agent": {appleUA}}
	resp, err := a.client().Do(req)
	if err != nil {
		return apAnswer{}, errors.New("apple library: could not reach Apple Music")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxJSON+1))
	if err != nil || len(b) > maxJSON {
		return apAnswer{}, errors.New("apple library: answer unreadable or too large")
	}
	return apAnswer{resp.StatusCode, b}, nil
}

// relaxations are plainer variants of a parameter set Apple refused with 400 (apple_library.py).
func relaxations(p map[string]string) []map[string]string {
	without := func(drop ...string) map[string]string {
		out := map[string]string{}
		for k, v := range p {
			out[k] = v
		}
		for _, d := range drop {
			delete(out, d)
		}
		return out
	}
	var vs []map[string]string
	if _, ok := p["include"]; ok {
		vs = append(vs, without("include"))
	}
	if _, ok := p["limit"]; ok {
		v := without("include", "limit")
		v["limit"] = "25"
		vs = append(vs, v, without("include", "limit"))
	}
	return vs
}

func withParams(u string, p map[string]string) string {
	if len(p) == 0 {
		return u
	}
	q := neturl.Values{}
	for k, v := range p {
		q.Set(k, v)
	}
	if strings.Contains(u, "?") {
		return u + "&" + q.Encode()
	}
	return u + "?" + q.Encode()
}

// get fetches one library page. A 400 is retried with plainer parameters; a refused
// scraped Bearer is retried with DevToken. Errors carry Apple's own detail, never a token.
func (a Apple) get(ctx context.Context, ref string, params map[string]string) (json.RawMessage, error) {
	if a.A == nil || a.A.UserToken == "" {
		return nil, errors.New("apple library: not connected")
	}
	u, err := a.resolve(ref)
	if err != nil {
		return nil, err
	}
	bearers := a.bearers(ctx)
	if len(bearers) == 0 {
		return nil, errors.New("apple library: could not read Apple Music's web token")
	}
	var ans apAnswer
	for i, bearer := range bearers {
		if ans, err = a.do(ctx, withParams(u, params), bearer); err != nil {
			return nil, err
		}
		if ans.status == 400 && params != nil {
			for _, v := range relaxations(params) {
				if ans, err = a.do(ctx, withParams(u, v), bearer); err != nil {
					return nil, err
				}
				if ans.status != 400 {
					break
				}
			}
		}
		if ans.status != 401 || i == len(bearers)-1 {
			break
		}
	}
	switch {
	case ans.status == 401:
		return nil, refused{"Apple Music session expired. Connect your Apple Music account again in My Library"}
	case ans.status == 403:
		return nil, refused{"Apple Music library access was denied for this account. Turn on Sync Library (iCloud Music Library), then connect again"}
	case ans.status >= 400 || ans.status < 200:
		msg := fmt.Sprintf("Apple Music library request failed (HTTP %d)", ans.status)
		if d := appleDetail(ans.body, append([]string{a.A.UserToken, a.DevToken}, bearers...)); d != "" {
			msg += ": " + d
		}
		return nil, errors.New(msg)
	}
	return ans.body, nil
}

// appleDetail reads Apple's error titles/details, with any credential cut out.
func appleDetail(body []byte, creds []string) string {
	var v struct {
		Errors []struct{ Title, Detail string } `json:"errors"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	var parts []string
	for i, e := range v.Errors {
		if i == 2 {
			break
		}
		parts = append(parts, strings.Trim(e.Title+": "+e.Detail, ": "))
	}
	s := strings.Join(parts, "; ")
	for _, c := range creds { // redact before the cut, so no token prefix survives it
		if c = strings.TrimPrefix(c, "Bearer "); len(c) >= 4 {
			s = strings.ReplaceAll(s, c, "[redacted]")
		}
	}
	if len(s) > 300 {
		n := 300
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return s
}

type apArtwork struct {
	URL           string `json:"url"`
	Width, Height int
}

func (w *apArtwork) url() string {
	if w == nil || !strings.HasPrefix(w.URL, "https://") {
		return ""
	}
	sz := func(n int) string {
		if n <= 0 {
			n = 1200
		}
		return strconv.Itoa(n)
	}
	return strings.NewReplacer("{w}", sz(w.Width), "{h}", sz(w.Height)).Replace(w.URL)
}

type apItem struct {
	ID         string `json:"id"`
	Attributes struct {
		Name          string          `json:"name"`
		ArtistName    string          `json:"artistName"`
		AlbumName     string          `json:"albumName"`
		CuratorName   string          `json:"curatorName"`
		PlaylistType  string          `json:"playlistType"`
		Description   json.RawMessage `json:"description"`
		ReleaseDate   string          `json:"releaseDate"`
		ISRC          string          `json:"isrc"`
		ContentRating string          `json:"contentRating"`
		GenreNames    []string        `json:"genreNames"`
		AudioTraits   []string        `json:"audioTraits"`
		Duration      int             `json:"durationInMillis"`
		TrackNumber   int             `json:"trackNumber"`
		DiscNumber    int             `json:"discNumber"`
		TrackCount    int             `json:"trackCount"`
		Artwork       *apArtwork      `json:"artwork"`
	} `json:"attributes"`
	Relationships struct {
		Catalog struct {
			Data []*struct {
				Attributes struct {
					ISRC string `json:"isrc"`
				} `json:"attributes"`
			} `json:"data"`
		} `json:"catalog"`
		Tracks struct {
			Meta struct {
				Total int `json:"total"`
			} `json:"meta"`
		} `json:"tracks"`
	} `json:"relationships"`
}

type apPage struct {
	Data []*apItem `json:"data"`
	Next string    `json:"next"`
	Meta struct {
		Total *int `json:"total"`
	} `json:"meta"`
}

// each walks a collection by its "next" links (≤ 200 pages).
func (a Apple) each(ctx context.Context, ref string, params map[string]string, visit func(*apItem)) (truncated bool, err error) {
	for p := 0; ref != ""; p++ {
		if p == maxPages {
			return true, nil
		}
		b, err := a.get(ctx, ref, params)
		if err != nil {
			if p == 0 {
				return false, err
			}
			return true, nil
		}
		var pg apPage
		if err := json.Unmarshal(b, &pg); err != nil {
			return p > 0, fmt.Errorf("apple library: %w", err)
		}
		for _, it := range pg.Data {
			if it != nil {
				visit(it)
			}
		}
		ref, params = pg.Next, nil // next carries its own query
	}
	return false, nil
}

// ErrRefused matches an answer where Apple turned the user's token down (401/403), not a network or server failure.
var ErrRefused = errors.New("apple library: token refused")

type refused struct{ msg string }

func (e refused) Error() string        { return e.msg }
func (e refused) Is(target error) bool { return target == ErrRefused }

// Validate proves the user token with one cheap library call.
func (a Apple) Validate(ctx context.Context) error {
	_, err := a.get(ctx, "/songs", map[string]string{"limit": "1"})
	return err
}

// Library reads the saved-songs count and the library playlists.
func (a Apple) Library(ctx context.Context) (AppleLibrary, error) {
	var lib AppleLibrary
	b, err := a.get(ctx, "/songs", map[string]string{"limit": "1"})
	if err != nil {
		return lib, err
	}
	var pg apPage
	if json.Unmarshal(b, &pg) == nil {
		if pg.Meta.Total != nil {
			lib.SongsCount = *pg.Meta.Total
		} else {
			lib.SongsCount = len(pg.Data)
		}
	}
	_, err = a.each(ctx, "/playlists", map[string]string{"limit": "100"}, func(it *apItem) {
		at := it.Attributes
		name, id := strings.TrimSpace(at.Name), strings.TrimSpace(it.ID)
		if name == "" || !apPlaylistID.MatchString(id) {
			return
		}
		owner := firstNonEmpty(at.CuratorName, at.PlaylistType, "Apple Music")
		desc := description(at.Description)
		algo := apAlgoNames.MatchString(name) || (strings.EqualFold(owner, "apple music") && apAlgoNames.MatchString(firstNonEmpty(desc, name)))
		lib.Playlists = append(lib.Playlists, LibPlaylist{ID: id, Name: name, URL: applePlaylistPx + id,
			ImageURL: at.Artwork.url(), Owner: owner, Description: desc,
			TrackCount: firstPositive(at.TrackCount, it.Relationships.Tracks.Meta.Total), Algorithmic: algo})
	})
	if err != nil {
		return lib, err
	}
	sortPlaylists(lib.Playlists)
	return lib, nil
}

func description(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var d struct{ Standard, Short, EditorialNotes string }
	if json.Unmarshal(raw, &d) == nil {
		return firstNonEmpty(d.Standard, d.Short, d.EditorialNotes)
	}
	return ""
}

// track converts a library song. Library ids (i.…) are never used as catalogue ids: the
// track is found by ISRC (from include=catalog) or title, like any other.
func (it *apItem) track() (meta.Track, bool) {
	at := it.Attributes
	title, artist := strings.TrimSpace(at.Name), strings.TrimSpace(at.ArtistName)
	if title == "" || artist == "" {
		return meta.Track{}, false
	}
	t := meta.Track{Title: title, Artist: artist, Album: firstNonEmpty(at.AlbumName), DurationMs: at.Duration,
		TrackNumber: at.TrackNumber, DiscNumber: at.DiscNumber, ArtURL: at.Artwork.url(), Genres: at.GenreNames,
		AudioTraits: at.AudioTraits, Source: "apple"}
	for _, p := range apArtistSep.Split(artist, -1) {
		if p = strings.TrimSpace(p); p != "" {
			t.Artists = append(t.Artists, p)
		}
	}
	isrc := at.ISRC
	if d := it.Relationships.Catalog.Data; isrc == "" && len(d) > 0 && d[0] != nil {
		isrc = d[0].Attributes.ISRC
	}
	if isrcRe.MatchString(isrc) {
		t.ISRC = strings.ToUpper(isrc)
	}
	if len(at.ReleaseDate) >= 10 {
		t.ReleaseDate = at.ReleaseDate[:10]
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	switch at.ContentRating {
	case "explicit", "clean":
		v := at.ContentRating == "explicit"
		t.Explicit = &v
	}
	return t, true
}

func (a Apple) tracks(ctx context.Context, ref string, r meta.Release, progress func(done, total int)) (meta.Release, error) {
	trunc, err := a.each(ctx, ref, map[string]string{"limit": "100", "include": "catalog"}, func(it *apItem) {
		if t, ok := it.track(); ok {
			r.Tracks = append(r.Tracks, t)
			if progress != nil && len(r.Tracks)%100 == 0 {
				progress(len(r.Tracks), 0)
			}
		}
	})
	if err != nil {
		return meta.Release{}, err
	}
	if trunc {
		r.Truncated, r.Note = true, "the library list stopped early"
	}
	if progress != nil {
		progress(len(r.Tracks), len(r.Tracks))
	}
	return playlist(r), nil
}

// Songs loads every saved song as one playlist release.
func (a Apple) Songs(ctx context.Context, progress func(done, total int)) (meta.Release, error) {
	return a.tracks(ctx, "/songs", meta.Release{Service: links.Apple, Kind: links.Playlist, Title: "Saved Songs", Artist: "Apple Music"}, progress)
}

// Playlist loads one library playlist (id p.…).
func (a Apple) Playlist(ctx context.Context, id string, progress func(done, total int)) (meta.Release, error) {
	if !apPlaylistID.MatchString(id) {
		return meta.Release{}, errors.New("apple library: bad playlist id")
	}
	r := meta.Release{Service: links.Apple, Kind: links.Playlist, Title: "Apple Music Playlist"}
	if b, err := a.get(ctx, "/playlists/"+id, nil); err == nil {
		var pg apPage
		if json.Unmarshal(b, &pg) == nil && len(pg.Data) > 0 && pg.Data[0] != nil {
			r.Title = firstNonEmpty(pg.Data[0].Attributes.Name, r.Title)
			r.ArtURL = pg.Data[0].Attributes.Artwork.url()
		}
	}
	return a.tracks(ctx, "/playlists/"+id+"/tracks", r, progress)
}

// Load implements meta.Loader for the Apple library pseudo-links.
func (a Apple) Load(ctx context.Context, l links.Link) (meta.Release, error) {
	var (
		r   meta.Release
		err error
	)
	switch l.Kind {
	case links.LibrarySongs:
		r, err = a.Songs(ctx, nil)
	case links.LibraryPlaylist:
		r, err = a.Playlist(ctx, l.ID, nil)
	default:
		return meta.Release{}, fmt.Errorf("apple library: unsupported link kind %q", l.Kind)
	}
	r.Link = l.Raw
	return r, err
}
