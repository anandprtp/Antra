package meta

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

const (
	spotifyWeb      = "https://open.spotify.com"
	spotifyAPI      = "https://api-partner.spotify.com"
	spotifySPClient = "https://spclient.wg.spotify.com"
	spotifyCTHost   = "https://clienttoken.spotify.com"
	// spotifyClientVersion is the web player version sent for a client token
	// (Python _CLIENT_VERSION_FALLBACK). shortcut: not scraped from the page; scrape it if clienttoken starts refusing it.
	spotifyClientVersion = "1.2.87.311.g2db0c2c4"
	spotifyUA            = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36"

	// The web player's own TOTP secret (base32) and version, as the public
	// Antra app uses them for open.spotify.com/api/token. SHA-1, 6 digits, 30 s.
	spotifyTOTPSecret  = "GM3TMMJTGYZTQNZVGM4DINJZHA4TGOBYGMZTCMRTGEYDSMJRHE4TEOBUG4YTCMRUGQ4DQOJUGQYTAMRRGA2TCMJSHE3TCMBY"
	spotifyTOTPVersion = "61"
	spotifyTOTPPeriod  = 30

	spotifyISRCWorkers  = 8
	spotifyBundleMinGap = 5 * time.Minute
)

// spotifyHashes are the persisted-query hashes from the web player bundle
// (read 2026-12-05) and its lazy chunks (public Python spotify_anon.py,
// spotify_library.py, podcast.py). A rotation is healed at run time.
var spotifyHashes = map[string]string{
	"getAlbum":                  "0b6ce3511e1b02e4a40fa95440f992acbe85080eb308af9194322d708fc1914f",
	"getTrack":                  "e7b1bf4e95cb3d733d48b442f93006e9712fd504e8b88d7a82e6e3bac9306a6b",
	"fetchPlaylist":             "9d10e82a075b6d371a5a8161fc8b1b802ca55971d52bb79d127a0251a432c57e",
	"searchDesktop":             "eef7cc54888d91bdd6802623477873caa3948ae173a0c34fd86827b267e94c03",
	"queryArtistDiscographyAll": "5e07d323febb57b4a56a42abbf781490e58764aa45feb6e3dc0591564fc56599",
	"queryArtistOverview":       "1ac33ddab5d39a3a9c27802774e6d78b9405cc188c6f75aed007df2a32737c72",
	"libraryV3":                 "973e511ca44261fda7eebac8b653155e7caee3675abb4fb110cc1b8c78b091c3",
	"fetchLibraryTracks":        "087278b20b743578a6262c2b0b4bcd20d879c503cc359a2285baf083ef944240",
	"getEpisodeOrChapter":       "8a62dbdeb7bd79605d7d68b01bcdf83f08bc6c6287ee1665ba012c748a4cf1f3",
	"queryPodcastEpisodes":      "8e2826c5993383566cc08bf9f5d3301b69513c3f6acb8d706286855e57bf44b2",
}

// spotifyChunks are the lazy web player chunks that hold the search and artist queries.
var spotifyChunks = []string{"xpui-routes-search", "xpui-routes-artist"}

// ErrSpotifyCookie: the sp_dc cookie did not sign in (expired, signed out or wrong).
var ErrSpotifyCookie = errors.New("spotify: the sp_dc cookie is not signed in")

// QueryOpts picks the GraphQL endpoint. The user library ops run on pathfinder v1 with a client token.
type QueryOpts struct {
	V1          bool // /pathfinder/v1/query instead of v2
	ClientToken bool // send a client-token header from clienttoken.spotify.com
}

var (
	spotifyIDRe     = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)
	spotifyBundleRe = regexp.MustCompile(`src="([^"]*/web-player\.[0-9a-f]+\.js)"`)
	spotifyOpRe     = regexp.MustCompile(`new [A-Za-z_$][\w$]*\.[A-Za-z_$][\w$]*\("([A-Za-z]\w*)","(?:query|mutation)","([0-9a-f]{64})"`)
	spotifyChunkOp  = regexp.MustCompile(`"([A-Za-z]\w*)","(?:query|mutation)","([0-9a-f]{64})"`)
	spotifyChunkNm  = regexp.MustCompile(`(\d+):"([^"]+)"`)
	spotifyChunkHx  = regexp.MustCompile(`(\d+):"([0-9a-f]{8})"`)
)

// Spotify loads tracks, albums and playlists anonymously through the web
// player's token and GraphQL, then fills ISRCs from spclient metadata.
// Use one *Spotify for many loads: the token and healed hashes are cached on it.
// One *Spotify per identity: SpDC set makes it the user's (never share it with
// anonymous callers), empty makes it anonymous.
type Spotify struct {
	HTTP                                *http.Client
	Web, API, SPClient, ClientTokenBase string // empty = the real sites
	SpDC                                string // the user's sp_dc cookie; "" = anonymous

	mu       sync.Mutex
	token    string
	tokenExp time.Time
	clientID string            // from the token answer; the client token is asked for it
	ctoken   string            // client token, dropped whenever the access token rotates
	hashes   map[string]string // op -> hash read from the bundle

	refreshMu sync.Mutex
	bundleAt  time.Time
}

func (s *Spotify) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return newClient()
}

// authClient is the client for requests that carry this instance's identity: the
// guarded credClient for a user instance, the normal one for an anonymous one.
func (s *Spotify) authClient() *http.Client {
	if s.SpDC == "" {
		return s.client()
	}
	return credClient(s.client(), s.Web, s.API, s.SPClient, s.ClientTokenBase)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// totp is RFC 6238 with HMAC-SHA1.
func totp(key []byte, t time.Time, period int64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(t.Unix()/period))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	h := m.Sum(nil)
	off := h[len(h)-1] & 0x0f
	code := binary.BigEndian.Uint32(h[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, code%mod)
}

func spotifyTOTP(t time.Time) string {
	key, _ := base32.StdEncoding.DecodeString(spotifyTOTPSecret) // constant, decodes
	return totp(key, t, spotifyTOTPPeriod, 6)
}

// accessToken returns the cached token, fetching a new one when it expired or
// equals stale (a token the caller just saw refused).
func (s *Spotify) accessToken(ctx context.Context, stale string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && s.token != stale && time.Now().Before(s.tokenExp) {
		return s.token, nil
	}
	code := spotifyTOTP(time.Now())
	reason := "init"
	hdr := http.Header{"User-Agent": {spotifyUA}, "Accept": {"application/json"}}
	if s.SpDC != "" {
		reason = "transport"
		hdr.Set("Cookie", "sp_dc="+s.SpDC)
		hdr.Set("App-Platform", "WebPlayer")
		hdr.Set("Referer", spotifyWeb+"/")
	}
	q := url.Values{"reason": {reason}, "productType": {"web-player"}, "totp": {code},
		"totpVer": {spotifyTOTPVersion}, "totpServer": {code}}
	var v struct {
		AccessToken string `json:"accessToken"`
		ExpiresMs   int64  `json:"accessTokenExpirationTimestampMs"`
		IsAnonymous bool   `json:"isAnonymous"`
		ClientID    string `json:"clientId"`
	}
	st, b, err := fetch(ctx, s.authClient(), http.MethodGet, orDefault(s.Web, spotifyWeb)+"/api/token?"+q.Encode(), hdr, nil)
	switch {
	case err != nil:
		return "", fmt.Errorf("spotify: token: %w", err)
	case s.SpDC != "" && (st == 401 || st == 403):
		return "", ErrSpotifyCookie
	case st < 200 || st > 299:
		return "", fmt.Errorf("spotify: token: HTTP %d", st)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return "", fmt.Errorf("spotify: token: %w", err)
	}
	if s.SpDC != "" && v.IsAnonymous {
		return "", ErrSpotifyCookie
	}
	if v.AccessToken == "" {
		return "", errors.New("spotify: no token in answer")
	}
	exp := time.UnixMilli(v.ExpiresMs).Add(-time.Minute)
	if v.ExpiresMs == 0 || exp.After(time.Now().Add(2*time.Hour)) {
		exp = time.Now().Add(30 * time.Minute)
	}
	s.token, s.tokenExp, s.clientID, s.ctoken = v.AccessToken, exp, v.ClientID, ""
	return s.token, nil
}

// clientToken returns the cached client token, asking clienttoken.spotify.com for one when none is held.
func (s *Spotify) clientToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctoken != "" {
		return s.ctoken, nil
	}
	var dev [16]byte
	rand.Read(dev[:])
	body, _ := json.Marshal(map[string]any{"client_data": map[string]any{
		"client_version": spotifyClientVersion, "client_id": s.clientID,
		"js_sdk_data": map[string]any{"device_brand": "unknown", "device_model": "unknown", "os": "windows",
			"os_version": "NT 10.0", "device_id": hex.EncodeToString(dev[:]), "device_type": "computer"}}})
	hdr := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}, "User-Agent": {spotifyUA}}
	st, b, err := fetch(ctx, s.authClient(), http.MethodPost, orDefault(s.ClientTokenBase, spotifyCTHost)+"/v1/clienttoken", hdr, body)
	if err != nil {
		return "", fmt.Errorf("spotify: client token: %w", err)
	}
	var v struct {
		ResponseType string `json:"response_type"`
		GrantedToken struct {
			Token string `json:"token"`
		} `json:"granted_token"`
	}
	if st != 200 || json.Unmarshal(b, &v) != nil || v.ResponseType != "RESPONSE_GRANTED_TOKEN_RESPONSE" || v.GrantedToken.Token == "" {
		return "", fmt.Errorf("spotify: client token refused (HTTP %d)", st)
	}
	s.ctoken = v.GrantedToken.Token
	return s.ctoken, nil
}

func (s *Spotify) hash(op string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h := s.hashes[op]; h != "" {
		return h
	}
	return spotifyHashes[op]
}

// bundleHash reads op's hash from the live web player bundle. One fetch per
// call, and at most one per spotifyBundleMinGap across calls.
func (s *Spotify) bundleHash(ctx context.Context, op string) (string, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if !s.bundleAt.IsZero() && time.Since(s.bundleAt) < spotifyBundleMinGap {
		return s.hash(op), nil // a recent fetch already stored what the bundle has
	}
	s.bundleAt = time.Now()
	c, web := s.client(), orDefault(s.Web, spotifyWeb)
	hdr := http.Header{"User-Agent": {spotifyUA}}
	st, idx, err := fetch(ctx, c, http.MethodGet, web+"/", hdr, nil)
	if err != nil || st != 200 {
		return "", fmt.Errorf("spotify: web player page: %v (HTTP %d)", err, st)
	}
	m := spotifyBundleRe.FindSubmatch(idx)
	if m == nil {
		return "", errors.New("spotify: web player bundle not found")
	}
	base, _ := url.Parse(web)
	bu, err := base.Parse(string(m[1]))
	if err != nil || !(bu.Host == base.Host || (bu.Scheme == "https" && bu.Host == "open.spotifycdn.com")) {
		return "", errors.New("spotify: web player bundle on an unexpected host")
	}
	st, js, err := fetch(ctx, c, http.MethodGet, bu.String(), hdr, nil)
	if err != nil || st != 200 {
		return "", fmt.Errorf("spotify: web player bundle: %v (HTTP %d)", err, st)
	}
	found := map[string]string{}
	for _, m := range spotifyOpRe.FindAllSubmatch(js, -1) {
		if _, ok := found[string(m[1])]; !ok {
			found[string(m[1])] = string(m[2])
		}
	}
	// Search and artist queries live in lazy chunks the main bundle maps by id.
	for name, h := range spotifyChunkMap(js) {
		cu, err := bu.Parse(name + "." + h + ".js") // beside the bundle
		if err != nil {
			continue
		}
		st, cj, err := fetch(ctx, c, http.MethodGet, cu.String(), hdr, nil)
		if err != nil || st != 200 {
			continue
		}
		for _, m := range spotifyChunkOp.FindAllSubmatch(cj, -1) {
			if _, ok := found[string(m[1])]; !ok {
				found[string(m[1])] = string(m[2])
			}
		}
	}
	s.mu.Lock()
	if s.hashes == nil {
		s.hashes = map[string]string{}
	}
	for k, v := range found {
		s.hashes[k] = v
	}
	s.mu.Unlock()
	return found[op], nil
}

// spotifyChunkMap reads the bundle's chunk-url function (`.u=e=>""+(({id:"name",...})[e]||e)+"."+({id:"hash8",...})[e]+".js"`)
// and returns name -> hash for the chunks in spotifyChunks.
func spotifyChunkMap(js []byte) map[string]string {
	i := bytes.Index(js, []byte(`.u=e=>""+(({`))
	if i < 0 {
		return nil
	}
	seg := js[i:min(len(js), i+80000)]
	names, hashes, ok := bytes.Cut(seg, []byte(`)[e]||e)+"."+(`))
	if !ok {
		return nil
	}
	hashes, _, _ = bytes.Cut(hashes, []byte("})"))
	hx := map[string]string{}
	for _, m := range spotifyChunkHx.FindAllSubmatch(hashes, -1) {
		hx[string(m[1])] = string(m[2])
	}
	out := map[string]string{}
	for _, m := range spotifyChunkNm.FindAllSubmatch(names, -1) {
		if h := hx[string(m[1])]; h != "" && slices.Contains(spotifyChunks, string(m[2])) {
			out[string(m[2])] = h
		}
	}
	return out
}

func staleHash(st int, body []byte) bool {
	return st == 412 || bytes.Contains(body, []byte("PersistedQueryNotFound")) || bytes.Contains(body, []byte("Invalid query hash"))
}

func (s *Spotify) query(ctx context.Context, op string, vars map[string]any, out any) error {
	return s.Query(ctx, op, vars, out, QueryOpts{})
}

// Query runs one persisted GraphQL query and decodes its data into out. A
// stale hash is healed from the bundle and its lazy chunks once; a second
// refusal is an error. A refused sp_dc is ErrSpotifyCookie.
func (s *Spotify) Query(ctx context.Context, op string, vars map[string]any, out any, o QueryOpts) error {
	h, healed, retried401 := s.hash(op), false, false
	path := "/pathfinder/v2/query"
	if o.V1 {
		path = "/pathfinder/v1/query"
	}
	var tok string
	for {
		var err error
		if tok, err = s.accessToken(ctx, tok); err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]any{"variables": vars, "operationName": op,
			"extensions": map[string]any{"persistedQuery": map[string]any{"version": 1, "sha256Hash": h}}})
		hdr := http.Header{"Authorization": {"Bearer " + tok}, "Content-Type": {"application/json"},
			"Accept": {"application/json"}, "App-Platform": {"WebPlayer"},
			"Spotify-App-Version": {"1.0.0"}, "User-Agent": {spotifyUA}}
		if o.ClientToken {
			ct, err := s.clientToken(ctx)
			if err != nil {
				return err
			}
			hdr.Set("client-token", ct)
		}
		st, b, err := fetch(ctx, s.authClient(), http.MethodPost, orDefault(s.API, spotifyAPI)+path, hdr, body)
		if err != nil {
			return fmt.Errorf("spotify: %w", err)
		}
		var r struct {
			Data json.RawMessage `json:"data"`
		}
		ok := st >= 200 && st <= 299 && json.Unmarshal(b, &r) == nil && len(r.Data) > 0 && string(r.Data) != "null"
		switch {
		case ok:
			if err := json.Unmarshal(r.Data, out); err != nil {
				return fmt.Errorf("spotify: %w", err)
			}
			return nil
		case st == 401 && !retried401:
			retried401 = true // tok is passed back as stale: a fresh one (and client token) is fetched
			continue
		case staleHash(st, b) && !healed:
			healed = true
			nh, err := s.bundleHash(ctx, op)
			if err != nil {
				return err
			}
			if nh == "" || nh == h {
				return fmt.Errorf("spotify: %s query hash rejected and the web player has no newer one", op)
			}
			h = nh
			continue
		}
		return fmt.Errorf("spotify: %s: HTTP %d", op, st)
	}
}

// --- payload shapes (every level may be null) ---

type spArtists struct {
	Items []struct {
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
	} `json:"items"`
}

func (a spArtists) names() []string {
	var out []string
	for _, it := range a.Items {
		if it.Profile.Name != "" {
			out = append(out, it.Profile.Name)
		}
	}
	return out
}

type spImage struct {
	Sources []struct {
		URL   string `json:"url"`
		Width int    `json:"width"`
	} `json:"sources"`
}

// best is the widest https source; the order Spotify lists them in varies.
func (im spImage) best() string {
	best, w := "", -1
	for _, s := range im.Sources {
		if u := httpsOnly(s.URL); u != "" && s.Width > w {
			best, w = u, s.Width
		}
	}
	return best
}

type spDate struct {
	ISOString string `json:"isoString"`
	Year      int    `json:"year"`
}

func (d spDate) String() string {
	if len(d.ISOString) >= 10 {
		return d.ISOString[:10]
	}
	if d.ISOString != "" {
		return d.ISOString
	}
	if d.Year > 0 {
		return strconv.Itoa(d.Year)
	}
	return ""
}

type spAlbumRef struct {
	Name     string    `json:"name"`
	Artists  spArtists `json:"artists"`
	CoverArt spImage   `json:"coverArt"`
	Date     spDate    `json:"date"`
}

type spTrack struct {
	URI           string     `json:"uri"`
	Name          string     `json:"name"`
	Artists       spArtists  `json:"artists"`
	FirstArtist   spArtists  `json:"firstArtist"`
	OtherArtists  spArtists  `json:"otherArtists"`
	Duration      spDuration `json:"duration"`
	TrackDuration spDuration `json:"trackDuration"`
	TrackNumber   int        `json:"trackNumber"`
	DiscNumber    int        `json:"discNumber"`
	ContentRating struct {
		Label string `json:"label"`
	} `json:"contentRating"`
	AlbumOfTrack spAlbumRef `json:"albumOfTrack"`
}

type spDuration struct {
	TotalMilliseconds int `json:"totalMilliseconds"`
}

func (t spTrack) id() string {
	if id, ok := strings.CutPrefix(t.URI, "spotify:track:"); ok && spotifyIDRe.MatchString(id) {
		return id
	}
	return ""
}

// explicit is nil when the payload states no rating (BUG-EXPL-1).
func (t spTrack) explicit() *bool {
	if t.ContentRating.Label == "" {
		return nil
	}
	v := strings.EqualFold(t.ContentRating.Label, "EXPLICIT")
	return &v
}

func (t spTrack) toTrack(album spAlbumRef) Track {
	artists := t.Artists.names()
	if len(artists) == 0 {
		artists = append(t.FirstArtist.names(), t.OtherArtists.names()...)
	}
	dur := t.Duration.TotalMilliseconds
	if dur == 0 {
		dur = t.TrackDuration.TotalMilliseconds
	}
	tr := Track{SpotifyID: t.id(), Title: t.Name, Artists: artists, Album: album.Name, DurationMs: dur,
		TrackNumber: t.TrackNumber, DiscNumber: t.DiscNumber, Explicit: t.explicit(),
		ArtURL: album.CoverArt.best(), ReleaseDate: album.Date.String(), Source: "spotify"}
	if len(artists) > 0 {
		tr.Artist = artists[0]
	}
	tr.AlbumArtist = strings.Join(album.Artists.names(), ", ")
	if tr.AlbumArtist == "" {
		tr.AlbumArtist = tr.Artist
	}
	if len(tr.ReleaseDate) >= 4 {
		tr.Year, _ = strconv.Atoi(tr.ReleaseDate[:4])
	}
	return tr
}

// Load implements Loader.
func (s *Spotify) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := s.load(ctx, l)
	if err == nil {
		r.Link = l.Raw
	}
	return stampRelease(r, string(l.Kind)), err
}

func (s *Spotify) load(ctx context.Context, l links.Link) (Release, error) {
	if !spotifyIDRe.MatchString(l.ID) {
		return Release{}, fmt.Errorf("spotify: bad id %q", l.ID)
	}
	var (
		r   Release
		ids []string
		err error
	)
	switch l.Kind {
	case links.Track:
		r, ids, err = s.loadTrack(ctx, l.ID)
	case links.Album:
		r, ids, err = s.loadAlbum(ctx, l.ID)
	case links.Playlist:
		r, ids, err = s.loadPlaylist(ctx, l.ID)
	default:
		return Release{}, fmt.Errorf("spotify: unsupported link kind %q", l.Kind)
	}
	if err != nil {
		return Release{}, err
	}
	r.Service, r.Kind = links.Spotify, l.Kind
	s.fillISRCs(ctx, r.Tracks, ids)
	return r, nil
}

func (s *Spotify) loadTrack(ctx context.Context, id string) (Release, []string, error) {
	var d struct {
		TrackUnion spTrack `json:"trackUnion"`
	}
	if err := s.query(ctx, "getTrack", map[string]any{"uri": "spotify:track:" + id}, &d); err != nil {
		return Release{}, nil, err
	}
	t := d.TrackUnion
	if t.Name == "" {
		return Release{}, nil, errors.New("spotify: no track in answer")
	}
	tr := t.toTrack(t.AlbumOfTrack)
	return Release{Title: tr.Title, Artist: tr.Artist, ArtURL: tr.ArtURL, Date: tr.ReleaseDate,
		Tracks: []Track{tr}}, []string{id}, nil
}

// spWalk calls page with the number of items received so far until the
// reported total is reached, a page comes back empty, or a cap is hit. page
// returns the items its answer held (0 also for a repeated first page) and the
// reported total. An error on the first page is returned as is.
func spWalk(page func(offset int) (got, total int, err error)) (truncated bool, note string, err error) {
	n, total := 0, 0
	for p := 0; ; p++ {
		if p == maxPages {
			return true, "stopped at 200 pages", nil
		}
		got, t, err := page(n)
		if err != nil {
			if n == 0 {
				return false, "", err
			}
			return true, "stopped early: " + err.Error(), nil
		}
		if t > 0 {
			total = t
		}
		if got == 0 {
			break
		}
		n += got
		if n >= maxTracks || (total > 0 && n >= total) {
			break
		}
	}
	if total > 0 && n < total {
		return true, fmt.Sprintf("got %d of %d tracks", n, total), nil
	}
	return false, "", nil
}

// sameHead reports a server that ignored offset and sent the last page again.
type sameHead struct{ prev string }

func (h *sameHead) repeated(first string) bool {
	r := first != "" && first == h.prev
	h.prev = first
	return r
}

func capTracks(tracks []Track, ids []string, trunc bool, note string) ([]Track, []string, bool, string) {
	if len(tracks) > maxTracks {
		return tracks[:maxTracks], ids[:maxTracks], true, "limited to 5000 tracks"
	}
	return tracks, ids, trunc, note
}

func (s *Spotify) loadAlbum(ctx context.Context, id string) (Release, []string, error) {
	var (
		album      spAlbumRef
		albumTotal int
		tracks     []Track
		ids        []string
		head       sameHead
	)
	trunc, note, err := spWalk(func(offset int) (int, int, error) {
		var d struct {
			AlbumUnion struct {
				spAlbumRef
				TracksV2 struct {
					Items []struct {
						Track *spTrack `json:"track"`
						spTrack
					} `json:"items"`
					TotalCount int `json:"totalCount"`
				} `json:"tracksV2"`
			} `json:"albumUnion"`
		}
		if err := s.query(ctx, "getAlbum", map[string]any{"uri": "spotify:album:" + id, "locale": "",
			"offset": offset, "limit": 300}, &d); err != nil {
			return 0, 0, err
		}
		au := d.AlbumUnion
		if offset == 0 {
			album = au.spAlbumRef
		}
		items, total := au.TracksV2.Items, au.TracksV2.TotalCount
		albumTotal = total
		page := make([]spTrack, len(items))
		for i, it := range items {
			page[i] = it.spTrack
			if it.Track != nil {
				page[i] = *it.Track
			}
		}
		if len(page) == 0 || head.repeated(page[0].URI) {
			return 0, total, nil
		}
		for i, t := range page {
			if t.Name == "" {
				continue
			}
			tr := t.toTrack(album)
			if tr.TrackNumber == 0 {
				tr.TrackNumber = offset + i + 1
			}
			if tr.DiscNumber == 0 {
				tr.DiscNumber = 1
			}
			tracks, ids = append(tracks, tr), append(ids, t.id())
		}
		return len(page), total, nil
	})
	if err != nil {
		return Release{}, nil, err
	}
	tracks, ids, trunc, note = capTracks(tracks, ids, trunc, note)
	if albumTotal >= len(tracks) { // the payload's own count, unless a cut made it smaller than what we hold
		for i := range tracks {
			tracks[i].TrackTotal, tracks[i].AlbumID = albumTotal, id
		}
	}
	return Release{Title: album.Name, Artist: strings.Join(album.Artists.names(), ", "),
		ArtURL: album.CoverArt.best(), Date: album.Date.String(), Tracks: tracks,
		Truncated: trunc, Note: note}, ids, nil
}

func (s *Spotify) loadPlaylist(ctx context.Context, id string) (Release, []string, error) {
	var (
		r      Release
		tracks []Track
		ids    []string
		head   sameHead
	)
	trunc, note, err := spWalk(func(offset int) (int, int, error) {
		var d struct {
			PlaylistV2 struct {
				Name    string `json:"name"`
				OwnerV2 struct {
					Data struct {
						Name     string `json:"name"`
						Username string `json:"username"`
					} `json:"data"`
				} `json:"ownerV2"`
				Images struct {
					Items []spImage `json:"items"`
				} `json:"images"`
				Content struct {
					Items []struct {
						ItemV2 struct {
							Data spTrack `json:"data"`
						} `json:"itemV2"`
					} `json:"items"`
					TotalCount int `json:"totalCount"`
				} `json:"content"`
			} `json:"playlistV2"`
		}
		if err := s.query(ctx, "fetchPlaylist", map[string]any{"uri": "spotify:playlist:" + id,
			"offset": offset, "limit": 1000, "enableWatchFeedEntrypoint": false}, &d); err != nil {
			return 0, 0, err
		}
		pl := d.PlaylistV2
		if offset == 0 {
			// HDR-1: the header shows the owner, and the widest cover.
			r.Title, r.Artist = pl.Name, orDefault(pl.OwnerV2.Data.Name, pl.OwnerV2.Data.Username)
			if len(pl.Images.Items) > 0 {
				r.ArtURL = pl.Images.Items[0].best()
			}
		}
		items, total := pl.Content.Items, pl.Content.TotalCount
		if len(items) == 0 || head.repeated(items[0].ItemV2.Data.URI) {
			return 0, total, nil
		}
		for _, it := range items {
			t := it.ItemV2.Data // a null item or itemV2 decodes empty and is skipped
			if t.Name == "" || t.id() == "" {
				continue
			}
			tracks, ids = append(tracks, t.toTrack(t.AlbumOfTrack)), append(ids, t.id())
		}
		return len(items), total, nil
	})
	if err != nil {
		return Release{}, nil, err
	}
	r.Tracks, ids, r.Truncated, r.Note = capTracks(tracks, ids, trunc, note)
	return r, ids, nil
}

// spotifyGID turns a base62 Spotify id into the 32-hex GID spclient uses.
func spotifyGID(base62 string) (string, error) {
	if !spotifyIDRe.MatchString(base62) {
		return "", fmt.Errorf("spotify: bad id %q", base62)
	}
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	n, b62 := new(big.Int), big.NewInt(62)
	for _, c := range base62 {
		n.Mul(n, b62).Add(n, big.NewInt(int64(strings.IndexRune(alphabet, c))))
	}
	if n.BitLen() > 128 {
		return "", fmt.Errorf("spotify: id %q out of range", base62)
	}
	return fmt.Sprintf("%032x", n), nil
}

// fillISRCs reads each track's ISRC from spclient metadata, 8 at a time. A
// failed or missing lookup leaves the ISRC empty; three 429s stop the rest.
func (s *Spotify) fillISRCs(ctx context.Context, tracks []Track, ids []string) {
	jobs := make(chan int)
	var wg sync.WaitGroup
	var throttled atomic.Int32
	for w := 0; w < spotifyISRCWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if throttled.Load() < 3 {
					tracks[i].ISRC = s.isrc(ctx, ids[i], &throttled)
				}
			}
		}()
	}
	for i := range tracks {
		if ids[i] != "" && tracks[i].ISRC == "" {
			jobs <- i
		}
	}
	close(jobs)
	wg.Wait()
}

// SearchTracks runs Spotify's own search (searchDesktop) for a song query. Hits carry no ISRC (Load a hit for it).
// The ISRC guess uses it where Deezer's search answers nothing (Deezer is not offered in some countries, e.g. India).
func (s *Spotify) SearchTracks(ctx context.Context, q string) ([]Track, error) {
	var out struct {
		SearchV2 struct {
			TracksV2 struct {
				Items []struct {
					Item struct {
						Data spTrack `json:"data"`
					} `json:"item"`
				} `json:"items"`
			} `json:"tracksV2"`
		} `json:"searchV2"`
	}
	if err := s.query(ctx, "searchDesktop", map[string]any{"searchTerm": q, "offset": 0, "limit": 10, "numberOfTopResults": 5,
		"includeAudiobooks": false, "includeArtistHasConcertsField": false, "includePreReleases": true,
		"includeLocalConcertsField": false, "includeAuthors": false}, &out); err != nil {
		return nil, err
	}
	var hits []Track
	for _, it := range out.SearchV2.TracksV2.Items {
		if d := it.Item.Data; d.id() != "" && d.Name != "" {
			hits = append(hits, d.toTrack(d.AlbumOfTrack))
		}
	}
	return hits, nil
}

func (s *Spotify) isrc(ctx context.Context, id string, throttled *atomic.Int32) string {
	gid, err := spotifyGID(id)
	if err != nil {
		return ""
	}
	tok := ""
	for attempt := 0; attempt < 2; attempt++ {
		if tok, err = s.accessToken(ctx, tok); err != nil {
			return ""
		}
		hdr := http.Header{"Authorization": {"Bearer " + tok}, "Accept": {"application/json"}, "User-Agent": {spotifyUA}}
		st, b, err := fetch(ctx, s.authClient(), http.MethodGet,
			orDefault(s.SPClient, spotifySPClient)+"/metadata/4/track/"+gid+"?market=from_token", hdr, nil)
		if err != nil {
			return ""
		}
		switch {
		case st == 401:
			continue
		case st == 429:
			throttled.Add(1)
			return ""
		case st != 200:
			return ""
		}
		var v struct {
			ExternalID []struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			} `json:"external_id"`
		}
		if json.Unmarshal(b, &v) != nil {
			return ""
		}
		for _, e := range v.ExternalID {
			if strings.EqualFold(e.Type, "isrc") && isrcRe.MatchString(e.ID) {
				return strings.ToUpper(e.ID)
			}
		}
		return ""
	}
	return ""
}
