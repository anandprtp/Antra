package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

// Amazon serves the JSON-LD page only to its crawler, so the loader asks as
// Googlebot, like the public Antra app does. No account is involved.
const amazonUA = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"

var (
	ldRe         = regexp.MustCompile(`(?is)<script[^>]+type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	amzHeaderRe  = regexp.MustCompile(`(?is)<music-detail-header\b([^>]*)>`)
	amzRowRe     = regexp.MustCompile(`(?is)<music-image-row\b([^>]*)>`)
	htmlAttrRe   = regexp.MustCompile(`([\w-]+)="([^"]*)"`)
	isoDurRe     = regexp.MustCompile(`^PT(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d+)?)S)?$`)
	clockRe      = regexp.MustCompile(`^(?:(\d+):)?(\d+):(\d{2})$`)
	explicitRe   = regexp.MustCompile(`(?i)\s*[\[(](explicit|clean)[\])]\s*$`)
	amzTrackIDRe = regexp.MustCompile(`(?:/tracks/|[?&]trackAsin=)([A-Z0-9]{10})\b`) // JSON-LD @id, playlist row href
)

// Amazon loads Music links from the page's schema.org JSON-LD. Base replaces
// https://music.amazon.<region> (tests).
type Amazon struct {
	HTTP *http.Client
	Base string
}

func (a Amazon) client() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return newClient()
}

func (a Amazon) pageURL(l links.Link) string {
	base := strings.TrimRight(a.Base, "/")
	if base == "" {
		region := l.Region
		if region == "" {
			region = "com"
		}
		base = "https://music.amazon." + region
	}
	seg := map[links.Kind]string{links.Track: "tracks", links.Album: "albums", links.Playlist: "playlists"}[l.Kind]
	return base + "/" + seg + "/" + l.ID
}

type ldArtist struct {
	Name string `json:"name"`
}

// ldArtists is byArtist as schema.org allows it: one object or a list.
type ldArtists []ldArtist

func (a *ldArtists) UnmarshalJSON(b []byte) error {
	var many []ldArtist
	if json.Unmarshal(b, &many) != nil {
		var one ldArtist
		if err := json.Unmarshal(b, &one); err != nil {
			return nil // unreadable credit = no artist, not a failed page
		}
		many = []ldArtist{one}
	}
	*a = many
	return nil
}

func (a ldArtists) names() string {
	var n []string
	for _, x := range a {
		if x.Name != "" {
			n = append(n, x.Name)
		}
	}
	return strings.Join(n, ", ")
}

type ldNode struct {
	Type       string    `json:"@type"`
	Name       string    `json:"name"`
	ByArtist   ldArtists `json:"byArtist"`
	InAlbum    ldArtist  `json:"inAlbum"`
	Date       string    `json:"datePublished"`
	Duration   string    `json:"duration"`
	ISRC       string    `json:"isrcCode"`
	Position   int       `json:"position"`
	Tracks     []ldNode  `json:"track"`
	NumTracks  int       `json:"numTracks"`
	Identifier string    `json:"@id"`
}

// Load implements Loader.
func (a Amazon) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := a.load(ctx, l)
	return stampRelease(r, string(l.Kind)), err
}

func (a Amazon) load(ctx context.Context, l links.Link) (Release, error) {
	if l.Kind != links.Track && l.Kind != links.Album && l.Kind != links.Playlist {
		return Release{}, fmt.Errorf("amazon: unsupported link kind %q", l.Kind)
	}
	status, page, err := fetch(ctx, a.client(), http.MethodGet, a.pageURL(l), http.Header{
		"User-Agent": {amazonUA}, "Accept-Language": {"en-US,en;q=0.9"}, "Accept": {"text/html,*/*"}}, nil)
	if err != nil {
		return Release{}, fmt.Errorf("amazon: %w", err)
	}
	if status < 200 || status > 299 {
		return Release{}, statusErr("amazon", status)
	}
	doc := string(page)
	artAlbum, headName := amzHeader(doc)
	switch l.Kind {
	case links.Playlist:
		return amzPlaylist(doc, headName, artAlbum)
	case links.Track:
		return amzTrack(doc, artAlbum)
	}
	return amzAlbum(doc, artAlbum)
}

// amzHeader returns the header image (https only) and headline.
func amzHeader(doc string) (art, name string) {
	for _, m := range amzHeaderRe.FindAllStringSubmatch(doc, -1) {
		at := attrs(m[1])
		if art == "" {
			art = httpsOnly(at["image-src"])
		}
		if name == "" {
			name = at["headline"]
		}
	}
	return art, name
}

func attrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range htmlAttrRe.FindAllStringSubmatch(s, -1) {
		out[m[1]] = html.UnescapeString(m[2])
	}
	return out
}

func ldOf(doc, want string) (ldNode, bool) {
	for _, m := range ldRe.FindAllStringSubmatch(doc, -1) {
		var n ldNode
		if json.Unmarshal([]byte(strings.TrimSpace(m[1])), &n) == nil && n.Type == want {
			return n, true
		}
	}
	return ldNode{}, false
}

func amzAlbum(doc, art string) (Release, error) {
	n, ok := ldOf(doc, "MusicAlbum")
	if !ok || len(n.Tracks) == 0 {
		return Release{}, fmt.Errorf("amazon: the album page has no track list (Amazon may have changed it)")
	}
	title := cleanAmzTitle(n.Name)
	r := Release{Service: links.Amazon, Kind: links.Album, Title: title, Artist: n.ByArtist.names(), ArtURL: art, Date: datePart(n.Date)}
	for i, it := range n.Tracks {
		if strings.TrimSpace(it.Name) == "" {
			continue
		}
		if len(r.Tracks) == maxTracks {
			r.Truncated, r.Note = true, "limited to 5000 tracks"
			break
		}
		tr := amzMakeTrack(it, title, n.ByArtist.names(), art, r.Date)
		tr.TrackNumber = it.Position
		if tr.TrackNumber == 0 {
			tr.TrackNumber = i + 1
		}
		r.Tracks = append(r.Tracks, tr)
	}
	if len(r.Tracks) == 0 {
		return Release{}, fmt.Errorf("amazon: the album page has no usable tracks")
	}
	return r, nil
}

func amzTrack(doc, art string) (Release, error) {
	n, ok := ldOf(doc, "MusicRecording")
	if !ok || strings.TrimSpace(n.Name) == "" {
		return Release{}, fmt.Errorf("amazon: the track page has no track data (Amazon may have changed it)")
	}
	tr := amzMakeTrack(n, cleanAmzTitle(n.InAlbum.Name), n.ByArtist.names(), art, datePart(n.Date))
	return Release{Service: links.Amazon, Kind: links.Track, Title: tr.Title, Artist: tr.Artist, ArtURL: art, Date: tr.ReleaseDate, Tracks: []Track{tr}}, nil
}

func amzMakeTrack(it ldNode, album, albumArtist, art, date string) Track {
	artist := it.ByArtist.names()
	if artist == "" {
		artist = albumArtist
	}
	t := Track{Title: strings.TrimSpace(it.Name), Artist: artist, Album: album, AlbumArtist: albumArtist,
		DurationMs: isoDurationMs(it.Duration), ArtURL: art, Source: "amazon", ReleaseDate: date}
	if artist != "" {
		t.Artists = []string{artist}
	}
	if t.AlbumArtist == "" {
		t.AlbumArtist = artist
	}
	if d := datePart(it.Date); d != "" {
		t.ReleaseDate = d
	}
	if isrcRe.MatchString(it.ISRC) {
		t.ISRC = strings.ToUpper(it.ISRC)
	}
	if m := amzTrackIDRe.FindStringSubmatch(it.Identifier); m != nil {
		t.AmazonASIN = m[1]
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	return t
}

// amzPlaylist reads the page's rows; a playlist page has no JSON-LD track list.
func amzPlaylist(doc, name, art string) (Release, error) {
	r := Release{Service: links.Amazon, Kind: links.Playlist, Title: name, ArtURL: art}
	for _, m := range amzRowRe.FindAllStringSubmatch(doc, -1) {
		at := attrs(m[1])
		if !strings.Contains(at["primary-href"], "trackAsin=") || at["primary-text"] == "" {
			continue
		}
		if len(r.Tracks) == maxTracks {
			r.Truncated, r.Note = true, "limited to 5000 tracks"
			break
		}
		t := Track{Title: at["primary-text"], Artist: at["secondary-text-1"], Album: at["secondary-text-2"],
			DurationMs: clockMs(at["duration"]), ArtURL: httpsOnly(at["image-src"]), Source: "amazon", TrackNumber: len(r.Tracks) + 1}
		if t.Artist != "" {
			t.Artists = []string{t.Artist}
		}
		if m := amzTrackIDRe.FindStringSubmatch(at["primary-href"]); m != nil {
			t.AmazonASIN = m[1]
		}
		if t.ArtURL == "" {
			t.ArtURL = art
		}
		r.Tracks = append(r.Tracks, t)
	}
	if len(r.Tracks) == 0 {
		return Release{}, fmt.Errorf("amazon: no tracks found on the playlist page (it may be private)")
	}
	if r.Title == "" {
		r.Title = "Amazon Music playlist"
	}
	return r, nil
}

// cleanAmzTitle drops the " [Explicit]" tag Amazon appends to album names.
func cleanAmzTitle(s string) string { return strings.TrimSpace(explicitRe.ReplaceAllString(s, "")) }

// isoDurationMs reads PT3M20S; 0 means unknown.
func isoDurationMs(s string) int {
	m := isoDurRe.FindStringSubmatch(s)
	if m == nil || s == "PT" {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.ParseFloat(m[3], 64)
	return int((float64(h*3600+mi*60) + sec) * 1000)
}

// clockMs reads "3:20" or "1:03:46".
func clockMs(s string) int {
	m := clockRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	return ((h*60+mi)*60 + sec) * 1000
}
