// Package links turns pasted text into typed links and follows short links
// under a strict per-service host allow-list. It imports nothing internal.
package links

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Service string
type Kind string

const (
	Spotify      Service = "spotify"
	Apple        Service = "apple"
	Amazon       Service = "amazon"
	Tidal        Service = "tidal"
	Qobuz        Service = "qobuz"
	Deezer       Service = "deezer"
	SoundCloud   Service = "soundcloud"
	YouTubeMusic Service = "youtubemusic"
)

const (
	Track       Kind = "track"
	Album       Kind = "album"
	Playlist    Kind = "playlist"
	Unsupported Kind = "unsupported"

	Artist          Kind = "artist"
	Liked           Kind = "liked"            // Spotify Liked Songs (ID "tracks")
	LibrarySongs    Kind = "library_songs"    // Apple Music library songs (ID "songs")
	LibraryPlaylist Kind = "library_playlist" // Apple Music library playlist (ID p.…)
	Show            Kind = "show"             // podcast show
	Episode         Kind = "episode"          // podcast episode
)

// Link is one parsed pasted link. A short link has an empty Kind and ID until Resolve.
type Link struct {
	Raw     string
	Service Service
	Kind    Kind
	ID      string
	Region  string
	Note    string
	Parent  string // Apple Podcasts episode: the show id (iTunes lookup needs it)
}

const (
	MaxLinks = 50
	maxHops  = 5
)

var (
	reAlnum  = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	reNum    = regexp.MustCompile(`^[0-9]+$`)
	reUUID   = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	reAppleP = regexp.MustCompile(`^pl\.[A-Za-z0-9]+$`)
	reSlug   = regexp.MustCompile(`^[A-Za-z0-9_.~-]+$`)
	reSCSlug = regexp.MustCompile(`^[\p{L}\p{N}_.~-]+$`)
	reCC     = regexp.MustCompile(`^[a-z]{2}$`)
	reLang   = regexp.MustCompile(`^[a-z]{2}(-[a-z]{2})?$`)
	reYT     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	reLibPl  = regexp.MustCompile(`^p\.[A-Za-z0-9]+$`)
	rePodID  = regexp.MustCompile(`^id([0-9]+)$`)
)

var amazonTLDs = map[string]bool{"com": true, "co.uk": true, "de": true, "fr": true, "it": true, "es": true,
	"co.jp": true, "com.au": true, "ca": true, "in": true, "com.br": true, "com.mx": true}

// hosts lists exact hostnames per service. Amazon's TLD family is handled separately.
var hosts = map[Service][]string{
	Spotify:      {"open.spotify.com"},
	Apple:        {"music.apple.com"},
	Tidal:        {"tidal.com", "www.tidal.com", "listen.tidal.com", "play.tidal.com"},
	Qobuz:        {"open.qobuz.com", "play.qobuz.com", "www.qobuz.com", "qobuz.com"},
	Deezer:       {"deezer.com", "www.deezer.com"},
	SoundCloud:   {"soundcloud.com", "www.soundcloud.com", "m.soundcloud.com"},
	YouTubeMusic: {"music.youtube.com"},
}

// shortHosts maps a short-link host to its service; its extra hosts are what a hop may land on.
var shortHosts = map[string]Service{
	"link.deezer.com": Deezer, "deezer.page.link": Deezer, "spotify.link": Spotify,
	"on.soundcloud.com": SoundCloud, "tidal.link": Tidal, // not amzn.to: it lands on amazon.* product pages
}
var shortExtra = map[Service][]string{Spotify: {"spotify.app.link"}}

func hostIs(svc Service, h string) bool {
	for _, x := range hosts[svc] {
		if h == x {
			return true
		}
	}
	return svc == Amazon && amazonRegion(h) != ""
}

func amazonRegion(h string) string {
	if t, ok := strings.CutPrefix(h, "music.amazon."); ok && amazonTLDs[t] {
		return t
	}
	return ""
}

// hopAllowed reports whether a redirect may visit h, given the service of the first host.
// intermediate reports a short or interstitial host that is followed without parsing.
func intermediate(svc Service, h string) bool {
	if shortHosts[h] == svc {
		return true
	}
	for _, x := range shortExtra[svc] {
		if h == x {
			return true
		}
	}
	return false
}

func hopAllowed(svc Service, h string) bool {
	return hostIs(svc, h) || intermediate(svc, h)
}

func unsupported(raw string, svc Service, note string) Link {
	return Link{Raw: raw, Service: svc, Kind: Unsupported, Note: note + " (not supported yet)"}
}

// Parse recognises one link. Unsupported-but-known shapes return Kind Unsupported with a Note.
func Parse(raw string) (Link, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Link{}, errors.New("empty link")
	}
	if rest, ok := strings.CutPrefix(raw, "spotify:"); ok {
		return parseSpotifyURI(raw, rest)
	}
	if rest, ok := strings.CutPrefix(raw, "apple-music://library/"); ok {
		return parseAppleLibrary(raw, strings.Split(rest, "/"))
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Link{}, fmt.Errorf("not a link: %q", raw)
	}
	if u.User != nil {
		return Link{}, errors.New("link has embedded credentials")
	}
	h := strings.ToLower(u.Hostname())
	segs := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	if svc, ok := shortHosts[h]; ok {
		return Link{Raw: raw, Service: svc, Note: "short link"}, nil
	}
	switch {
	case hostIs(Spotify, h):
		return parseSpotify(raw, segs)
	case hostIs(Apple, h):
		return parseApple(raw, segs, u.Query())
	case h == "podcasts.apple.com":
		return parseApplePodcast(raw, segs, u.Query())
	case hostIs(Amazon, h):
		return parseAmazon(raw, amazonRegion(h), segs, u.Query())
	case hostIs(Tidal, h):
		return parseTidal(raw, segs)
	case hostIs(Qobuz, h):
		return parseQobuz(raw, h, segs)
	case hostIs(Deezer, h):
		return parseDeezer(raw, segs)
	case hostIs(SoundCloud, h):
		return parseSoundCloud(raw, segs)
	case hostIs(YouTubeMusic, h):
		return parseYT(raw, u)
	}
	return Link{}, fmt.Errorf("unsupported site: %s", h)
}

func kindOf(s string) Kind {
	switch s {
	case "track":
		return Track
	case "album":
		return Album
	case "playlist":
		return Playlist
	}
	return ""
}

func parseSpotifyURI(raw, rest string) (Link, error) {
	p := strings.Split(rest, ":")
	if len(p) == 2 {
		if k := kindOf(p[0]); k != "" {
			if !reAlnum.MatchString(p[1]) {
				return Link{}, errors.New("missing or bad Spotify id")
			}
			return Link{Raw: raw, Service: Spotify, Kind: k, ID: p[1]}, nil
		}
		if k := spotifyExtra[p[0]]; k != "" {
			if !reAlnum.MatchString(p[1]) {
				return Link{}, errors.New("missing or bad Spotify id")
			}
			return Link{Raw: raw, Service: Spotify, Kind: k, ID: p[1]}, nil
		}
	}
	return Link{}, errors.New("unrecognised Spotify URI")
}

func parseSpotify(raw string, segs []string) (Link, error) {
	region := ""
	if len(segs) > 0 && strings.HasPrefix(segs[0], "intl-") {
		region, segs = strings.TrimPrefix(segs[0], "intl-"), segs[1:]
	}
	if len(segs) == 0 {
		return Link{}, errors.New("no Spotify path")
	}
	if segs[0] == "collection" {
		if len(segs) == 2 && segs[1] == "tracks" {
			return Link{Raw: raw, Service: Spotify, Kind: Liked, ID: "tracks", Region: region}, nil
		}
		return unsupported(raw, Spotify, "collection links"), nil
	}
	k := kindOf(segs[0])
	if k == "" {
		k = spotifyExtra[segs[0]]
	}
	if k == "" {
		return Link{}, errors.New("unrecognised Spotify link")
	}
	if len(segs) < 2 || !reAlnum.MatchString(segs[1]) {
		return Link{}, errors.New("missing or bad Spotify id")
	}
	return Link{Raw: raw, Service: Spotify, Kind: k, ID: segs[1], Region: region}, nil
}

func parseApple(raw string, segs []string, q url.Values) (Link, error) {
	region := ""
	if len(segs) > 0 && reCC.MatchString(segs[0]) {
		region, segs = segs[0], segs[1:]
	}
	if len(segs) == 0 {
		return Link{}, errors.New("no Apple Music path")
	}
	last := segs[len(segs)-1]
	switch segs[0] {
	case "library":
		return parseAppleLibrary(raw, segs[1:])
	case "artist":
		if len(segs) < 2 || !reNum.MatchString(last) {
			return Link{}, errors.New("missing or bad Apple artist id")
		}
		return Link{Raw: raw, Service: Apple, Kind: Artist, ID: last, Region: region}, nil
	case "station", "music-video", "show", "podcast":
		return unsupported(raw, Apple, segs[0]+" links"), nil
	case "album":
		if i := q.Get("i"); i != "" {
			if !reNum.MatchString(i) {
				return Link{}, errors.New("bad Apple song id")
			}
			return Link{Raw: raw, Service: Apple, Kind: Track, ID: i, Region: region}, nil
		}
		if len(segs) < 2 || !reNum.MatchString(last) {
			return Link{}, errors.New("missing or bad Apple album id")
		}
		return Link{Raw: raw, Service: Apple, Kind: Album, ID: last, Region: region}, nil
	case "song":
		if len(segs) < 2 || !reNum.MatchString(last) {
			return Link{}, errors.New("missing or bad Apple song id")
		}
		return Link{Raw: raw, Service: Apple, Kind: Track, ID: last, Region: region}, nil
	case "playlist":
		if len(segs) < 2 || !reAppleP.MatchString(last) {
			return Link{}, errors.New("missing or bad Apple playlist id")
		}
		return Link{Raw: raw, Service: Apple, Kind: Playlist, ID: last, Region: region}, nil
	}
	return Link{}, errors.New("unrecognised Apple Music link")
}

var spotifyExtra = map[string]Kind{"artist": Artist, "show": Show, "episode": Episode}

// parseAppleLibrary reads the part after "library/": songs, or playlist/<p.id>.
func parseAppleLibrary(raw string, segs []string) (Link, error) {
	switch {
	case len(segs) == 1 && segs[0] == "songs":
		return Link{Raw: raw, Service: Apple, Kind: LibrarySongs, ID: "songs"}, nil
	case len(segs) == 2 && segs[0] == "playlist" && reLibPl.MatchString(segs[1]):
		return Link{Raw: raw, Service: Apple, Kind: LibraryPlaylist, ID: segs[1]}, nil
	case len(segs) == 2 && segs[0] == "playlist":
		return Link{}, errors.New("missing or bad Apple library playlist id")
	}
	return unsupported(raw, Apple, "library links"), nil
}

// parseApplePodcast reads podcasts.apple.com/<cc>/podcast/<slug>/id<n>[?i=<episode>].
func parseApplePodcast(raw string, segs []string, q url.Values) (Link, error) {
	region := ""
	if len(segs) > 0 && reCC.MatchString(segs[0]) {
		region, segs = segs[0], segs[1:]
	}
	if len(segs) < 2 || segs[0] != "podcast" {
		return Link{}, errors.New("unrecognised Apple Podcasts link")
	}
	m := rePodID.FindStringSubmatch(segs[len(segs)-1])
	if m == nil {
		return Link{}, errors.New("missing or bad Apple Podcasts id")
	}
	if i := q.Get("i"); i != "" {
		if !reNum.MatchString(i) {
			return Link{}, errors.New("bad Apple Podcasts episode id")
		}
		return Link{Raw: raw, Service: Apple, Kind: Episode, ID: i, Parent: m[1], Region: region}, nil
	}
	return Link{Raw: raw, Service: Apple, Kind: Show, ID: m[1], Region: region}, nil
}

func parseAmazon(raw, region string, segs []string, q url.Values) (Link, error) {
	if len(segs) == 0 {
		return Link{}, errors.New("no Amazon Music path")
	}
	var k Kind
	switch segs[0] {
	case "albums":
		k = Album
	case "tracks":
		k = Track
	case "playlists":
		k = Playlist
	default:
		return Link{}, errors.New("unrecognised Amazon Music link")
	}
	if len(segs) < 2 || !reAlnum.MatchString(segs[1]) {
		return Link{}, errors.New("missing or bad Amazon id")
	}
	if t := q.Get("trackAsin"); k == Album && t != "" {
		if !reAlnum.MatchString(t) {
			return Link{}, errors.New("bad Amazon track id")
		}
		return Link{Raw: raw, Service: Amazon, Kind: Track, ID: t, Region: region}, nil
	}
	return Link{Raw: raw, Service: Amazon, Kind: k, ID: segs[1], Region: region}, nil
}

func parseTidal(raw string, segs []string) (Link, error) {
	if len(segs) > 0 && segs[0] == "browse" {
		segs = segs[1:]
	}
	if len(segs) == 0 {
		return Link{}, errors.New("no Tidal path")
	}
	k := kindOf(segs[0])
	if k == "" {
		return Link{}, errors.New("unrecognised Tidal link")
	}
	ok := func(s string) bool {
		if k == Playlist {
			return reUUID.MatchString(s)
		}
		return reNum.MatchString(s)
	}
	// an optional name segment may sit between the kind and the id (TIDAL-URL-1)
	id := ""
	for _, i := range []int{1, 2} {
		if i < len(segs) && ok(segs[i]) {
			id = segs[i] // when both are ids, the last wins
		}
	}
	if id == "" {
		return Link{}, errors.New("missing or bad Tidal id")
	}
	return Link{Raw: raw, Service: Tidal, Kind: k, ID: id}, nil
}

func parseQobuz(raw, host string, segs []string) (Link, error) {
	region := ""
	if host == "www.qobuz.com" || host == "qobuz.com" {
		if len(segs) == 0 {
			return Link{}, errors.New("no Qobuz path")
		}
		region, segs = segs[0], segs[1:]
	}
	if len(segs) < 2 {
		return Link{}, errors.New("missing Qobuz id")
	}
	k := kindOf(strings.TrimSuffix(segs[0], "s"))
	if k == "" {
		return Link{}, errors.New("unrecognised Qobuz link")
	}
	id := segs[len(segs)-1]
	if !reSlug.MatchString(id) {
		return Link{}, errors.New("missing or bad Qobuz id")
	}
	return Link{Raw: raw, Service: Qobuz, Kind: k, ID: id, Region: region}, nil
}

func parseDeezer(raw string, segs []string) (Link, error) {
	if len(segs) > 0 && reLang.MatchString(segs[0]) {
		segs = segs[1:]
	}
	if len(segs) < 2 {
		return Link{}, errors.New("missing Deezer id")
	}
	k := kindOf(segs[0])
	if k == "" {
		return Link{}, errors.New("unrecognised Deezer link")
	}
	if !reNum.MatchString(segs[1]) {
		return Link{}, errors.New("missing or bad Deezer id")
	}
	return Link{Raw: raw, Service: Deezer, Kind: k, ID: segs[1]}, nil
}

var scUserPages = map[string]bool{"tracks": true, "albums": true, "sets": true, "reposts": true, "likes": true,
	"following": true, "followers": true, "popular-tracks": true, "comments": true, "spotlight": true}
var scReserved = map[string]bool{"discover": true, "search": true, "you": true, "stream": true, "upload": true,
	"charts": true, "settings": true, "pages": true, "feed": true, "stations": true}

func parseSoundCloud(raw string, segs []string) (Link, error) {
	if len(segs) < 2 || scReserved[segs[0]] {
		return Link{}, errors.New("not a SoundCloud track or set")
	}
	for _, s := range segs {
		if !reSCSlug.MatchString(s) {
			return Link{}, errors.New("bad SoundCloud path")
		}
	}
	if segs[1] == "sets" {
		if len(segs) < 3 {
			return Link{}, errors.New("missing SoundCloud set name")
		}
		return Link{Raw: raw, Service: SoundCloud, Kind: Playlist, ID: strings.Join(segs[:3], "/")}, nil
	}
	if scUserPages[segs[1]] {
		return unsupported(raw, SoundCloud, "profile pages"), nil
	}
	return Link{Raw: raw, Service: SoundCloud, Kind: Track, ID: segs[0] + "/" + segs[1]}, nil
}

func parseYT(raw string, u *url.URL) (Link, error) {
	q := u.Query()
	switch strings.Trim(u.Path, "/") {
	case "watch":
		if v := q.Get("v"); reYT.MatchString(v) {
			return Link{Raw: raw, Service: YouTubeMusic, Kind: Track, ID: v}, nil
		}
		return Link{}, errors.New("missing YouTube Music video id")
	case "playlist":
		l := q.Get("list")
		if !reYT.MatchString(l) {
			return Link{}, errors.New("missing YouTube Music list id")
		}
		k := Playlist
		if strings.HasPrefix(l, "OLAK5uy_") {
			k = Album
		}
		return Link{Raw: raw, Service: YouTubeMusic, Kind: k, ID: l}, nil
	}
	return Link{}, errors.New("unrecognised YouTube Music link")
}

// Split parses every whitespace-separated token. Duplicates collapse, at most MaxLinks
// links are kept, and every token that is not a link yields one junk message.
func Split(text string) (links []Link, junk []string) {
	seen := map[string]bool{}
	capped := false
	for _, line := range strings.Split(text, "\n") {
		var bad string
		for _, tok := range strings.Fields(line) {
			tok = strings.Trim(tok, "<>\"'(),;")
			l, err := Parse(tok)
			if err != nil {
				if bad == "" {
					bad = err.Error()
				}
				continue
			}
			key := string(l.Service) + "|" + string(l.Kind) + "|" + l.ID
			if l.ID == "" { // short or unsupported links have no id: tell them apart by text
				key += "|" + l.Raw
			}
			if seen[key] {
				continue
			}
			if len(links) >= MaxLinks {
				if !capped {
					junk = append(junk, fmt.Sprintf("more than %d links: the rest were ignored", MaxLinks))
					capped = true
				}
				continue
			}
			seen[key] = true
			links = append(links, l)
		}
		if bad != "" {
			m := strings.TrimSpace(line) + ": " + bad
			if r := []rune(m); len(r) > 80 {
				m = string(r[:80]) + "..."
			}
			junk = append(junk, m)
		}
	}
	return links, junk
}

// Resolve follows a short link. Each Location is checked against the first service's
// host allow-list before it is requested. Non-short links are returned unchanged.
func Resolve(ctx context.Context, c *http.Client, l Link) (Link, error) {
	u, err := url.Parse(l.Raw)
	if err != nil {
		return l, err
	}
	svc, short := shortHosts[strings.ToLower(u.Hostname())]
	if !short {
		return l, nil
	}
	if c == nil {
		c = http.DefaultClient
	}
	cc := *c
	cc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	errShort := errors.New("unsupported short link")
	cur := *u
	cur.Scheme = "https" // a pasted http:// short link is upgraded; every hop must be https
	for hop := 0; ; hop++ {
		if cur.Scheme != "https" || cur.User != nil || !hopAllowed(svc, strings.ToLower(cur.Hostname())) {
			return l, errShort
		}
		rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		req, err := http.NewRequestWithContext(rctx, http.MethodGet, cur.String(), nil)
		if err != nil {
			cancel()
			return l, err
		}
		resp, err := cc.Do(req)
		if err != nil {
			cancel()
			return l, err
		}
		loc := resp.Header.Get("Location")
		code := resp.StatusCode
		resp.Body.Close()
		cancel()
		if code < 300 || code > 399 || loc == "" {
			return l, errShort
		}
		if hop >= maxHops {
			return l, errors.New("unsupported short link: too many redirects")
		}
		next, err := cur.Parse(loc)
		if err != nil {
			return l, errShort
		}
		nh := strings.ToLower(next.Hostname())
		if !hopAllowed(svc, nh) || next.User != nil || next.Scheme != "https" {
			return l, errShort
		}
		if intermediate(svc, nh) {
			cur = *next
			continue
		}
		r, err := Parse(next.String())
		if err != nil {
			return l, err
		}
		if r.Kind != "" {
			r.Raw = l.Raw
			return r, nil
		}
		cur = *next
	}
}
