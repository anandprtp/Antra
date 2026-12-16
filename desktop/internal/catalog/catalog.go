// Package catalog is client-side search, artist discography and Discover from
// the public Spotify and Apple Music endpoints. It never calls the Antra gateway.
package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	lookupTimeout = 15 * time.Second
	maxJSON       = 8 << 20
	itunesBase    = "https://itunes.apple.com"
	ampBase       = "https://amp-api.music.apple.com"
	spotifyWeb    = "https://open.spotify.com"
	appleWeb      = "https://music.apple.com"
)

// CatalogRow is one search hit, release or Discover card.
type CatalogRow struct {
	Kind, ID, Title, Artist, Album, Year, ArtURL, URL string
	DurationMs                                        int
	Explicit                                          *bool // nil = the source did not say
}

// SearchResult: Source is the service that actually answered.
type SearchResult struct {
	Rows   []CatalogRow
	Source string
	Note   string
}

// Catalog needs one anonymous *meta.Spotify and one *meta.Apple (their tokens are cached on them).
type Catalog struct {
	Spotify        *meta.Spotify
	Apple          *meta.Apple
	Dir            string // where discover_cache.json lives; "" = no cache
	Storefront     string // Apple storefront, "" = us
	PreferExplicit bool
	Now            func() time.Time // test seam
}

func (c *Catalog) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Catalog) storefront() string {
	if len(c.Storefront) == 2 {
		return strings.ToLower(c.Storefront)
	}
	return "us"
}

func (c *Catalog) httpc() *http.Client {
	if c.Apple != nil && c.Apple.HTTP != nil {
		return c.Apple.HTTP
	}
	return meta.Client()
}

func (c *Catalog) itunes() string {
	if c.Apple != nil && c.Apple.ITunes != "" {
		return c.Apple.ITunes
	}
	return itunesBase
}

func (c *Catalog) amp() string {
	if c.Apple != nil && c.Apple.AMPBase != "" {
		return c.Apple.AMPBase
	}
	return ampBase
}

// getJSON GETs u (15 s, body capped at 8 MiB) and decodes a 2xx answer into out.
func (c *Catalog) getJSON(ctx context.Context, u string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpc().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxJSON+1))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if len(b) > maxJSON {
		return fmt.Errorf("answer larger than %d MiB", maxJSON>>20)
	}
	return json.Unmarshal(b, out)
}

func httpsOnly(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "https://") {
		return s
	}
	return ""
}

var (
	spIDRe  = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)
	sfRe    = regexp.MustCompile(`^[a-z]{2}$`)
	itArtRe = regexp.MustCompile(`/\d+x\d+bb\.jpg$`)
)

func spID(uri string) string {
	id := uri[strings.LastIndex(uri, ":")+1:]
	if spIDRe.MatchString(id) {
		return id
	}
	return ""
}

// Search runs one search. A Spotify search that fails or finds nothing falls back to Apple Music.
func (c *Catalog) Search(ctx context.Context, query, kind, source string) SearchResult {
	query = strings.TrimSpace(query)
	res := SearchResult{Rows: []CatalogRow{}, Source: source}
	if query == "" || (kind != "song" && kind != "album" && kind != "artist") {
		return res
	}
	if source == "spotify" && c.Spotify != nil {
		rows, err := c.spotifySearch(ctx, query, kind)
		if err == nil && len(rows) > 0 {
			res.Rows = rows
			return res
		}
		res.Note = "Spotify did not find anything, so these are Apple Music results."
		if err != nil {
			res.Note = "Spotify is not answering right now, so these are Apple Music results."
		}
	}
	res.Source = "apple"
	rows, err := c.appleSearch(ctx, query, kind)
	if err != nil {
		res.Note = "Search is not available right now. Check your connection and try again."
		return res
	}
	res.Rows = rows
	return res
}

func yearStr(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// ---- Spotify ----

type spImg struct {
	Sources []struct {
		URL   string `json:"url"`
		Width int    `json:"width"`
	} `json:"sources"`
}

// pick is the https source whose width is closest to want.
func (i spImg) pick(want int) string {
	best, d := "", 1<<30
	for _, s := range i.Sources {
		w := s.Width
		if w == 0 {
			w = want
		}
		if u := httpsOnly(s.URL); u != "" && abs(w-want) < d {
			best, d = u, abs(w-want)
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

type spNames struct {
	Items []struct {
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
	} `json:"items"`
}

func (n spNames) join() string {
	var out []string
	for _, it := range n.Items {
		if it.Profile.Name != "" {
			out = append(out, it.Profile.Name)
		}
	}
	return strings.Join(out, ", ")
}

type spSearch struct {
	SearchV2 struct {
		TracksV2 struct {
			Items []struct {
				Item struct {
					Data struct {
						URI           string  `json:"uri"`
						Name          string  `json:"name"`
						Artists       spNames `json:"artists"`
						ContentRating struct {
							Label string `json:"label"`
						} `json:"contentRating"`
						Duration struct {
							TotalMilliseconds int `json:"totalMilliseconds"`
						} `json:"duration"`
						AlbumOfTrack struct {
							Name     string `json:"name"`
							CoverArt spImg  `json:"coverArt"`
						} `json:"albumOfTrack"`
					} `json:"data"`
				} `json:"item"`
			} `json:"items"`
		} `json:"tracksV2"`
		AlbumsV2 struct {
			Items []struct {
				Data struct {
					URI      string  `json:"uri"`
					Name     string  `json:"name"`
					Artists  spNames `json:"artists"`
					CoverArt spImg   `json:"coverArt"`
					Date     struct {
						Year int `json:"year"`
					} `json:"date"`
				} `json:"data"`
			} `json:"items"`
		} `json:"albumsV2"`
		Artists struct {
			Items []struct {
				Data struct {
					URI     string `json:"uri"`
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
					Visuals struct {
						AvatarImage spImg `json:"avatarImage"`
					} `json:"visuals"`
				} `json:"data"`
			} `json:"items"`
		} `json:"artists"`
		Playlists struct {
			Items []spPlaylistItem `json:"items"`
		} `json:"playlists"`
	} `json:"searchV2"`
}

type spPlaylistItem struct {
	Data struct {
		URI     string `json:"uri"`
		Name    string `json:"name"`
		OwnerV2 struct {
			Data struct {
				Name string `json:"name"`
			} `json:"data"`
		} `json:"ownerV2"`
		Images struct {
			Items []spImg `json:"items"`
		} `json:"images"`
	} `json:"data"`
}

func (c *Catalog) spotifySearchRaw(ctx context.Context, query string, limit int) (spSearch, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	var out spSearch
	err := c.Spotify.Query(ctx, "searchDesktop", map[string]any{
		"searchTerm": query, "offset": 0, "limit": limit, "numberOfTopResults": 5,
		"includeAudiobooks": false, "includeArtistHasConcertsField": false, "includePreReleases": true,
		"includeLocalConcertsField": false, "includeAuthors": false}, &out, meta.QueryOpts{})
	return out, err
}

func (c *Catalog) spotifySearch(ctx context.Context, query, kind string) ([]CatalogRow, error) {
	r, err := c.spotifySearchRaw(ctx, query, 25)
	if err != nil {
		return nil, err
	}
	rows := []CatalogRow{}
	switch kind {
	case "song":
		for _, it := range r.SearchV2.TracksV2.Items {
			d := it.Item.Data
			id := spID(d.URI)
			if id == "" || d.Name == "" {
				continue
			}
			row := CatalogRow{Kind: "song", ID: id, Title: d.Name, Artist: d.Artists.join(), Album: d.AlbumOfTrack.Name,
				ArtURL: d.AlbumOfTrack.CoverArt.pick(300), URL: spotifyWeb + "/track/" + id, DurationMs: d.Duration.TotalMilliseconds}
			if d.ContentRating.Label != "" {
				v := strings.EqualFold(d.ContentRating.Label, "EXPLICIT")
				row.Explicit = &v
			}
			rows = append(rows, row)
		}
	case "album":
		for _, it := range r.SearchV2.AlbumsV2.Items {
			d := it.Data
			id := spID(d.URI)
			if id == "" || d.Name == "" {
				continue
			}
			rows = append(rows, CatalogRow{Kind: "album", ID: id, Title: d.Name, Artist: d.Artists.join(),
				Year: yearStr(d.Date.Year), ArtURL: d.CoverArt.pick(300), URL: spotifyWeb + "/album/" + id})
		}
	case "artist":
		for _, it := range r.SearchV2.Artists.Items {
			d := it.Data
			id := spID(d.URI)
			if id == "" || d.Profile.Name == "" {
				continue
			}
			rows = append(rows, CatalogRow{Kind: "artist", ID: id, Title: d.Profile.Name,
				ArtURL: d.Visuals.AvatarImage.pick(300), URL: spotifyWeb + "/artist/" + id})
		}
	}
	return rows, nil
}

// ---- Apple Music / iTunes ----

type itSearch struct {
	Results []struct {
		TrackID, CollectionID, ArtistID int64
		TrackName                       string `json:"trackName"`
		CollectionName                  string `json:"collectionName"`
		ArtistName                      string `json:"artistName"`
		TrackViewURL                    string `json:"trackViewUrl"`
		CollectionViewURL               string `json:"collectionViewUrl"`
		ArtistViewURL                   string `json:"artistLinkUrl"`
		ArtworkURL100                   string `json:"artworkUrl100"`
		TrackTimeMillis                 int    `json:"trackTimeMillis"`
		TrackExplicitness               string `json:"trackExplicitness"`
		CollectionExplicitness          string `json:"collectionExplicitness"`
		ReleaseDate                     string `json:"releaseDate"`
	} `json:"results"`
}

func (c *Catalog) appleSearch(ctx context.Context, query, kind string) ([]CatalogRow, error) {
	entity := map[string]string{"song": "song", "album": "album", "artist": "musicArtist"}[kind]
	q := url.Values{"term": {query}, "entity": {entity}, "limit": {"25"}, "media": {"music"}, "country": {c.storefront()}}
	var r itSearch
	if err := c.getJSON(ctx, c.itunes()+"/search?"+q.Encode(), &r); err != nil {
		return nil, err
	}
	rows := []CatalogRow{}
	for _, it := range r.Results {
		switch kind {
		case "song":
			u := cleanITunesURL(it.TrackViewURL)
			if it.TrackName == "" || u == "" {
				continue
			}
			rows = append(rows, CatalogRow{Kind: "song", ID: fmt.Sprint(it.TrackID), Title: it.TrackName, Artist: it.ArtistName,
				Album: it.CollectionName, ArtURL: itunesArt(it.ArtworkURL100), URL: u, DurationMs: it.TrackTimeMillis,
				Year: isoYear(it.ReleaseDate), Explicit: itExplicit(it.TrackExplicitness)})
		case "album":
			u := cleanITunesURL(it.CollectionViewURL)
			if it.CollectionName == "" || u == "" {
				continue
			}
			rows = append(rows, CatalogRow{Kind: "album", ID: fmt.Sprint(it.CollectionID), Title: it.CollectionName, Artist: it.ArtistName,
				ArtURL: itunesArt(it.ArtworkURL100), URL: u, Year: isoYear(it.ReleaseDate), Explicit: itExplicit(it.CollectionExplicitness)})
		case "artist":
			if it.ArtistName == "" || it.ArtistID == 0 {
				continue
			}
			rows = append(rows, CatalogRow{Kind: "artist", ID: fmt.Sprint(it.ArtistID), Title: it.ArtistName,
				URL: fmt.Sprintf("%s/%s/artist/%d", appleWeb, c.storefront(), it.ArtistID)})
		}
	}
	if kind == "artist" {
		c.fillArtistArt(ctx, rows)
	}
	return rows, nil
}

func itExplicit(s string) *bool {
	switch s {
	case "explicit":
		v := true
		return &v
	case "notExplicit", "cleaned":
		v := false
		return &v
	}
	return nil
}

// cleanITunesURL drops iTunes' uo=4 tracking parameter; only https links are kept.
func cleanITunesURL(u string) string {
	for _, sep := range []string{"&uo=", "?uo="} {
		if i := strings.Index(u, sep); i >= 0 {
			u = u[:i]
		}
	}
	return httpsOnly(u)
}

func itunesArt(u string) string { return httpsOnly(itArtRe.ReplaceAllString(u, "/300x300bb.jpg")) }

func isoYear(d string) string {
	if len(d) >= 4 && strings.Trim(d[:4], "0123456789") == "" {
		return d[:4]
	}
	return ""
}

type apArtwork struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (a apArtwork) url(size int) string {
	u := strings.NewReplacer("{w}", fmt.Sprint(size), "{h}", fmt.Sprint(size)).Replace(a.URL)
	return httpsOnly(u)
}

// fillArtistArt sets artist pictures from the catalogue API in one call. Best effort.
func (c *Catalog) fillArtistArt(ctx context.Context, rows []CatalogRow) {
	if c.Apple == nil || len(rows) == 0 {
		return
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	var r struct {
		Data []struct {
			ID         string `json:"id"`
			Attributes struct {
				Artwork apArtwork `json:"artwork"`
			} `json:"attributes"`
		} `json:"data"`
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	if _, err := c.Apple.AMP(ctx, fmt.Sprintf("%s/v1/catalog/%s/artists?ids=%s", c.amp(), c.storefront(), strings.Join(ids, ",")), &r); err != nil {
		return
	}
	art := map[string]string{}
	for _, d := range r.Data {
		art[d.ID] = d.Attributes.Artwork.url(300)
	}
	for i := range rows {
		rows[i].ArtURL = art[rows[i].ID]
	}
}
