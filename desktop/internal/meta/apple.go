package meta

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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

const (
	appleWeb    = "https://music.apple.com"
	appleAMP    = "https://amp-api.music.apple.com"
	appleAPI    = "https://api.music.apple.com"
	appleITunes = "https://itunes.apple.com"
)

// appleFallbackStorefronts is tried, in this order, when the link's own
// storefront does not carry the item (same list as the public Antra app).
var appleFallbackStorefronts = []string{"cn", "tw", "hk", "jp", "kr", "gb", "au"}

var (
	appleStorefrontRe = regexp.MustCompile(`^[a-z]{2}$`)
	appleIDRe         = regexp.MustCompile(`^(\d+|pl\.[A-Za-z0-9._-]+)$`)
	appleBundleRe     = regexp.MustCompile(`src="((?:https://[^"/]+)?/assets/index[^"]*\.js)"`)
	appleJWTRe        = regexp.MustCompile(`"(eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)"`)
)

// Apple loads songs, albums and playlists from the public catalogue API with
// the anonymous developer token the web player ships, falling back to the
// iTunes lookup for songs and albums. Use one *Apple for many loads: the token
// is cached on it.
type Apple struct {
	HTTP                 *http.Client
	Web, AMPBase, ITunes string // empty = the real sites
	// UserToken is the user's media-user-token; sent as Music-User-Token on /v1/me/ URLs only.
	UserToken string

	mu       sync.Mutex
	token    string
	tokenExp time.Time
}

func (a *Apple) client() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return newClient()
}

// accessToken returns the cached developer token, scraping a new one from the
// web player when none is cached, it expired, or it equals stale.
func (a *Apple) accessToken(ctx context.Context, stale string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && a.token != stale && time.Now().Before(a.tokenExp) {
		return a.token, nil
	}
	web := orDefault(a.Web, appleWeb)
	hdr := http.Header{"User-Agent": {spotifyUA}}
	st, page, err := fetch(ctx, a.client(), http.MethodGet, web+"/us/browse", hdr, nil)
	if err != nil || st != 200 {
		return "", fmt.Errorf("apple: web player page: %v (HTTP %d)", err, st)
	}
	m := appleBundleRe.FindSubmatch(page)
	if m == nil {
		return "", errors.New("apple: web player bundle not found")
	}
	base, _ := url.Parse(web)
	bu, err := base.Parse(string(m[1]))
	if err != nil || bu.Host != base.Host {
		return "", errors.New("apple: web player bundle on an unexpected host")
	}
	st, js, err := fetch(ctx, a.client(), http.MethodGet, bu.String(), hdr, nil)
	if err != nil || st != 200 {
		return "", fmt.Errorf("apple: web player bundle: %v (HTTP %d)", err, st)
	}
	t := appleJWTRe.FindSubmatch(js)
	if t == nil {
		return "", errors.New("apple: no developer token in the web player")
	}
	a.token = string(t[1])
	a.tokenExp = time.Now().Add(30 * time.Minute)
	if exp := jwtExpiry(a.token); !exp.IsZero() && exp.Add(-time.Minute).Before(a.tokenExp) {
		a.tokenExp = exp.Add(-time.Minute)
	}
	return a.token, nil
}

func jwtExpiry(tok string) time.Time {
	p := strings.Split(tok, ".")
	if len(p) != 3 {
		return time.Time{}
	}
	b, err := base64.RawURLEncoding.DecodeString(p[1])
	if err != nil {
		return time.Time{}
	}
	var c struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(b, &c) != nil || c.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(c.Exp, 0)
}

// Token returns the public web developer token (scraped, cached).
func (a *Apple) Token(ctx context.Context) (string, error) { return a.accessToken(ctx, "") }

func (a *Apple) amp(ctx context.Context, u string, out any) (int, error) { return a.AMP(ctx, u, out) }

// AMP GETs one amp-api / api.music.apple.com URL with the developer token (and
// Music-User-Token on /v1/me/ paths) and decodes a 2xx body into out. Any other
// host is refused before a request. It returns the HTTP status, so a caller can
// tell a 404 from a failure. A 401 gets one retry with a fresh token.
func (a *Apple) AMP(ctx context.Context, u string, out any) (int, error) {
	pu, err := url.Parse(u)
	ok := err == nil && pu.User == nil
	if ok {
		base, _ := url.Parse(orDefault(a.AMPBase, appleAMP))
		h := pu.Scheme + "://" + pu.Host
		ok = h == base.Scheme+"://"+base.Host || h == appleAMP || h == appleAPI
	}
	if !ok {
		return 0, errors.New("apple: not an Apple Music API URL")
	}
	tok, stale := "", ""
	for try := 0; ; try++ {
		var err error
		if tok, err = a.accessToken(ctx, stale); err != nil {
			return 0, err
		}
		hdr := http.Header{"User-Agent": {spotifyUA}, "Accept": {"application/json"},
			"Authorization": {"Bearer " + tok}, "Origin": {appleWeb}}
		if a.UserToken != "" && strings.HasPrefix(pu.Path, "/v1/me/") {
			hdr.Set("Music-User-Token", a.UserToken)
		}
		c := a.client()
		if a.UserToken != "" { // the user's token rides on this request: guard hosts and redirects
			c = credClient(c, a.AMPBase)
		}
		st, b, err := fetch(ctx, c, http.MethodGet, u, hdr, nil)
		if err != nil {
			return 0, err
		}
		if st == 401 && try == 0 {
			stale = tok
			continue
		}
		if st < 200 || st > 299 {
			return st, fmt.Errorf("apple: HTTP %d", st)
		}
		if err := json.Unmarshal(b, out); err != nil {
			return st, fmt.Errorf("apple: %w", err)
		}
		return st, nil
	}
}

// --- payload shapes (every level may be null) ---

type apAttrs struct {
	Name          string   `json:"name"`
	ArtistName    string   `json:"artistName"`
	AlbumName     string   `json:"albumName"`
	AlbumArtist   string   `json:"albumArtistName"`
	CuratorName   string   `json:"curatorName"`
	ReleaseDate   string   `json:"releaseDate"`
	ISRC          string   `json:"isrc"`
	ContentRating string   `json:"contentRating"`
	GenreNames    []string `json:"genreNames"`
	ComposerName  string   `json:"composerName"`
	AudioTraits   []string `json:"audioTraits"`
	ISWC          string   `json:"iswc"`
	UPC           string   `json:"upc"`
	RecordLabel   string   `json:"recordLabel"`
	TrackCount    int      `json:"trackCount"`
	Duration      int      `json:"durationInMillis"`
	TrackNumber   int      `json:"trackNumber"`
	DiscNumber    int      `json:"discNumber"`
	Artwork       *struct {
		URL string `json:"url"`
	} `json:"artwork"`
	Previews []struct {
		URL string `json:"url"`
	} `json:"previews"`
}

type apItem struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	Attributes apAttrs `json:"attributes"`
}

type apPage struct {
	Data []apItem `json:"data"`
	Next string   `json:"next"`
}

func (a apAttrs) art() string {
	if a.Artwork == nil {
		return ""
	}
	return httpsOnly(strings.NewReplacer("{w}", "3000", "{h}", "3000").Replace(a.Artwork.URL))
}

func (a apAttrs) explicit() *bool {
	var v bool
	switch a.ContentRating {
	case "explicit":
		v = true
	case "clean":
		v = false
	default:
		return nil
	}
	return &v
}

var artistSplitRe = regexp.MustCompile(`(?i)\s*[,&]\s*|\s+(?:and|feat\.?|ft\.?)\s+`)

// splitArtists breaks Apple's single "A, B & C" credit into names, as the
// public Antra app does. Artist keeps the full string.
func splitArtists(s string) []string {
	var out []string
	for _, p := range artistSplitRe.Split(s, -1) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return []string{s}
	}
	return out
}

func isSong(it apItem) bool { return it.Type == "" || it.Type == "songs" }

// trackOf converts one catalogue song. ok is false for rows with no usable name.
func (it apItem) track() (Track, bool) {
	a := it.Attributes
	if a.Name == "" || a.ArtistName == "" || !isSong(it) {
		return Track{}, false
	}
	t := Track{Title: a.Name, Artist: a.ArtistName, Artists: splitArtists(a.ArtistName),
		Album: a.AlbumName, AlbumArtist: a.AlbumArtist, ISRC: strings.ToUpper(a.ISRC),
		ReleaseDate: a.ReleaseDate, DurationMs: a.Duration, TrackNumber: a.TrackNumber,
		DiscNumber: a.DiscNumber, Explicit: a.explicit(), ArtURL: a.art(), Source: "apple",
		Genres: a.GenreNames, Composer: a.ComposerName, AudioTraits: a.AudioTraits, ISWC: a.ISWC,
		UPC: a.UPC, Label: a.RecordLabel}
	if len(a.Previews) > 0 {
		t.PreviewURL = httpsOnly(a.Previews[0].URL)
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	return t, true
}

func storefrontsFor(sf string) []string {
	out := []string{sf}
	for _, f := range appleFallbackStorefronts {
		if f != sf {
			out = append(out, f)
		}
	}
	return out
}

// Load implements Loader.
func (a *Apple) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := a.load(ctx, l)
	if err == nil {
		r.Link = l.Raw
	}
	return stampRelease(r, string(l.Kind)), err
}

func (a *Apple) load(ctx context.Context, l links.Link) (Release, error) {
	if !appleIDRe.MatchString(l.ID) {
		return Release{}, fmt.Errorf("apple: bad id %q", l.ID)
	}
	sf := l.Region
	if !appleStorefrontRe.MatchString(sf) {
		sf = "us"
	}
	var (
		r   Release
		err error
	)
	switch l.Kind {
	case links.Track:
		r, err = a.loadSong(ctx, l.ID, sf)
	case links.Album:
		r, err = a.loadAlbum(ctx, l.ID, sf)
	case links.Playlist:
		r, err = a.loadPlaylist(ctx, l.ID, sf)
	default:
		return Release{}, fmt.Errorf("apple: unsupported link kind %q", l.Kind)
	}
	if err != nil {
		return Release{}, err
	}
	r.Service, r.Kind = links.Apple, l.Kind
	return r, nil
}

func (a *Apple) catalog(sf string) string {
	return orDefault(a.AMPBase, appleAMP) + "/v1/catalog/" + sf
}

func (a *Apple) loadSong(ctx context.Context, id, sf string) (Release, error) {
	for _, f := range storefrontsFor(sf) {
		var p apPage
		st, err := a.amp(ctx, a.catalog(f)+"/songs/"+id+"?extend=audioTraits", &p)
		if err == nil && len(p.Data) > 0 {
			if t, ok := p.Data[0].track(); ok {
				return Release{Title: t.Title, Artist: t.Artist, ArtURL: t.ArtURL, Date: t.ReleaseDate, Tracks: []Track{t}}, nil
			}
		}
		if err != nil && st != 404 {
			break // a failure that no other storefront would cure: use the lookup
		}
	}
	songs, _, err := a.itunesSongs(ctx, id, sf)
	if err != nil {
		return Release{}, err
	}
	if len(songs) == 0 {
		return Release{}, errors.New("apple: song not found")
	}
	t := songs[0]
	return Release{Title: t.Title, Artist: t.Artist, ArtURL: t.ArtURL, Date: t.ReleaseDate, Tracks: []Track{t}}, nil
}

// itunesSongs looks id up in the iTunes lookup API, trying the link's
// storefront and then the fallbacks until one carries songs. It returns the
// songs and the collection row (album) when there is one.
func (a *Apple) itunesSongs(ctx context.Context, id, sf string) ([]Track, *itCollection, error) {
	base := orDefault(a.ITunes, appleITunes)
	var lastErr error
	for _, f := range storefrontsFor(sf) {
		q := url.Values{"id": {id}, "entity": {"song"}, "limit": {"200"}, "country": {f}}
		var res struct {
			Results []itItem `json:"results"`
		}
		st, b, err := fetch(ctx, a.client(), http.MethodGet, base+"/lookup?"+q.Encode(), http.Header{"User-Agent": {spotifyUA}}, nil)
		if err == nil && st == 404 {
			continue
		}
		if err == nil && (st < 200 || st > 299) {
			err = fmt.Errorf("HTTP %d", st)
		}
		if err == nil {
			err = json.Unmarshal(b, &res)
		}
		if err != nil {
			lastErr = err
			break // a failure another storefront would not cure
		}
		var songs []Track
		var coll *itCollection
		for i := range res.Results {
			it := res.Results[i]
			switch {
			case it.WrapperType == "collection" && coll == nil:
				c := itCollection{Name: it.CollectionName, Artist: it.ArtistName, Art: it.art(), Date: it.ReleaseDate, Count: it.TrackCount}
				coll = &c
			case it.WrapperType == "track" && it.Kind == "song":
				if t, ok := it.track(); ok {
					songs = append(songs, t)
				}
			}
		}
		if len(songs) > 0 {
			return songs, coll, nil
		}
	}
	if lastErr != nil {
		return nil, nil, fmt.Errorf("apple: lookup: %w", lastErr)
	}
	return nil, nil, nil
}

type itCollection struct {
	Name, Artist, Art, Date string
	Count                   int
}

type itItem struct {
	WrapperType    string `json:"wrapperType"`
	Kind           string `json:"kind"`
	TrackName      string `json:"trackName"`
	ArtistName     string `json:"artistName"`
	CollectionName string `json:"collectionName"`
	ReleaseDate    string `json:"releaseDate"`
	Millis         int    `json:"trackTimeMillis"`
	TrackNumber    int    `json:"trackNumber"`
	DiscNumber     int    `json:"discNumber"`
	TrackCount     int    `json:"trackCount"`
	CollectionID   int    `json:"collectionId"`
	Genre          string `json:"primaryGenreName"`
	Explicitness   string `json:"trackExplicitness"`
	ISRC           string `json:"isrc"`
	Preview        string `json:"previewUrl"`
	Art100         string `json:"artworkUrl100"`
}

var itArtRe = regexp.MustCompile(`/\d+x\d+bb\.jpg$`)

func (it itItem) art() string {
	return httpsOnly(itArtRe.ReplaceAllString(it.Art100, "/1200x1200bb.jpg"))
}

func (it itItem) track() (Track, bool) {
	if it.TrackName == "" || it.ArtistName == "" {
		return Track{}, false
	}
	t := Track{Title: it.TrackName, Artist: it.ArtistName, Artists: splitArtists(it.ArtistName),
		Album: it.CollectionName, ISRC: strings.ToUpper(it.ISRC),
		DurationMs: it.Millis, TrackNumber: it.TrackNumber, DiscNumber: it.DiscNumber,
		ArtURL: it.art(), PreviewURL: httpsOnly(it.Preview), Source: "apple", TrackTotal: it.TrackCount}
	if it.Genre != "" {
		t.Genres = []string{it.Genre}
	}
	if it.CollectionID != 0 {
		t.AlbumID = strconv.Itoa(it.CollectionID)
	}
	if len(it.ReleaseDate) >= 10 {
		t.ReleaseDate = it.ReleaseDate[:10]
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	switch it.Explicitness {
	case "explicit":
		v := true
		t.Explicit = &v
	case "cleaned", "notExplicit":
		v := false
		t.Explicit = &v
	}
	return t, true
}

func (a *Apple) loadAlbum(ctx context.Context, id, sf string) (Release, error) {
	for _, f := range storefrontsFor(sf) {
		r, st, err := a.catalogAlbum(ctx, id, f)
		if err == nil {
			return r, nil
		}
		if st != 404 {
			break // incomplete or failing pages: the lookup below is the answer
		}
	}
	songs, coll, err := a.itunesSongs(ctx, id, sf)
	if err != nil {
		return Release{}, err
	}
	if len(songs) == 0 {
		return Release{}, errors.New("apple: album not found")
	}
	r := Release{Tracks: songs}
	if coll != nil {
		r.Title, r.Artist, r.ArtURL, r.Date = coll.Name, coll.Artist, coll.Art, coll.Date
		if len(r.Date) >= 10 {
			r.Date = r.Date[:10]
		}
		for i := range r.Tracks {
			r.Tracks[i].Album, r.Tracks[i].AlbumArtist = coll.Name, coll.Artist
		}
		if coll.Count > len(songs) {
			r.Truncated, r.Note = true, fmt.Sprintf("got %d of %d tracks", len(songs), coll.Count)
		}
	}
	return r, nil
}

// catalogAlbum reads an album and every page of its tracks relationship. Any
// page that cannot be read is an error, never a short album.
func (a *Apple) catalogAlbum(ctx context.Context, id, sf string) (Release, int, error) {
	var d struct {
		Data []struct {
			Attributes    apAttrs `json:"attributes"`
			Relationships struct {
				Tracks *apPage `json:"tracks"`
			} `json:"relationships"`
		} `json:"data"`
	}
	st, err := a.amp(ctx, a.catalog(sf)+"/albums/"+id+"?include=tracks&extend=audioTraits", &d)
	if err != nil {
		return Release{}, st, err
	}
	if len(d.Data) == 0 || d.Data[0].Relationships.Tracks == nil {
		return Release{}, 0, errors.New("apple: no tracks in album answer")
	}
	al := d.Data[0].Attributes
	items, _, trunc, note, err := a.walk(ctx, d.Data[0].Relationships.Tracks, true)
	if err != nil {
		return Release{}, 0, err
	}
	r := Release{Title: al.Name, Artist: al.ArtistName, ArtURL: al.art(), Date: datePart(al.ReleaseDate),
		Truncated: trunc, Note: note}
	for _, it := range items {
		t, ok := it.track()
		if !ok {
			continue
		}
		if al.Name != "" {
			t.Album = al.Name
		}
		if al.ArtistName != "" {
			t.AlbumArtist = al.ArtistName
		}
		t.AlbumID, t.TrackTotal = id, al.TrackCount
		if t.UPC == "" {
			t.UPC = al.UPC
		}
		if t.Label == "" {
			t.Label = al.RecordLabel
		}
		if len(t.Genres) == 0 {
			t.Genres = al.GenreNames
		}
		if d := datePart(al.ReleaseDate); d != "" {
			t.ReleaseDate = d
			t.Year, _ = strconv.Atoi(d[:4])
		}
		r.Tracks = append(r.Tracks, t)
	}
	if len(r.Tracks) == 0 {
		return Release{}, 0, errors.New("apple: album has no songs")
	}
	return r, 0, nil
}

func datePart(s string) string {
	if len(s) >= 10 {
		s = s[:10]
	}
	if len(s) >= 4 {
		if _, err := strconv.Atoi(s[:4]); err == nil {
			return s
		}
	}
	return ""
}

// walk follows first.Next. When strict, a page that fails or cannot advance
// is an error (the caller then falls back); otherwise it ends the walk with
// Truncated set. Reaching 5,000 items is a cap, not a failure.
func (a *Apple) walk(ctx context.Context, first *apPage, strict bool) (items []apItem, next string, trunc bool, note string, err error) {
	items, next = append(items, first.Data...), first.Next
	head := ""
	if len(first.Data) > 0 {
		head = first.Data[0].ID
	}
	for p := 0; next != ""; p++ {
		if len(items) >= maxTracks {
			return items[:maxTracks], next, true, "limited to 5000 tracks", nil
		}
		fail := func(why string) ([]apItem, string, bool, string, error) {
			if strict {
				return nil, next, false, "", errors.New("apple: " + why)
			}
			return items, next, true, "stopped early: " + why, nil
		}
		if p == maxPages-1 {
			return fail("more than 200 pages")
		}
		if !strings.HasPrefix(next, "/v1/") || strings.Contains(next, "//") {
			return fail("bad next link")
		}
		u := orDefault(a.AMPBase, appleAMP) + next
		if !strings.Contains(u, "extend=") {
			sep := "?"
			if strings.Contains(u, "?") {
				sep = "&"
			}
			u += sep + "extend=audioTraits"
		}
		var pg apPage
		if _, e := a.amp(ctx, u, &pg); e != nil {
			return fail(e.Error())
		}
		if len(pg.Data) == 0 {
			return fail("an empty page before the end")
		}
		if pg.Data[0].ID != "" && pg.Data[0].ID == head {
			return fail("the server repeated a page")
		}
		head = pg.Data[0].ID
		items, next = append(items, pg.Data...), pg.Next
	}
	if len(items) > maxTracks {
		return items[:maxTracks], "", true, "limited to 5000 tracks", nil
	}
	return items, "", false, "", nil
}

func (a *Apple) loadPlaylist(ctx context.Context, id, sf string) (Release, error) {
	var meta struct {
		Data []struct {
			Attributes apAttrs `json:"attributes"`
		} `json:"data"`
	}
	found := ""
	for _, f := range storefrontsFor(sf) {
		st, err := a.amp(ctx, a.catalog(f)+"/playlists/"+id, &meta)
		if err == nil && len(meta.Data) > 0 {
			found = f
			break
		}
		if err != nil && st != 404 {
			return Release{}, err
		}
	}
	if found == "" {
		return Release{}, errors.New("apple: playlist not found (it must be public)")
	}
	at := meta.Data[0].Attributes
	var first apPage
	if _, err := a.amp(ctx, a.catalog(found)+"/playlists/"+id+"/tracks?limit=100&include=catalog&extend=audioTraits", &first); err != nil {
		return Release{}, err
	}
	items, _, trunc, note, _ := a.walk(ctx, &first, false)
	r := Release{Title: at.Name, Artist: at.CuratorName, ArtURL: at.art(), Truncated: trunc, Note: note}
	for _, it := range items {
		if t, ok := it.track(); ok {
			r.Tracks = append(r.Tracks, t)
		}
	}
	if len(r.Tracks) == 0 {
		return Release{}, errors.New("apple: playlist has no songs")
	}
	return r, nil
}
