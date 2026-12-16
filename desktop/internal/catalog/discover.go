package catalog

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Region is a Discover country; "global" is first.
type Region struct{ Code, Name string }

// Genre is an Apple Music genre.
type Genre struct{ ID, Name string }

// DiscoverResult: CachedAt is when the data was fetched (RFC 3339). Error is set when nothing could be loaded.
type DiscoverResult struct {
	TopAlbums, TopPlaylists, GenrePlaylists []CatalogRow
	CachedAt                                string
	Error                                   string
}

var regions = []Region{{"global", "Global"}, {"us", "United States"}, {"gb", "United Kingdom"}, {"in", "India"},
	{"ca", "Canada"}, {"au", "Australia"}, {"de", "Germany"}, {"fr", "France"}, {"es", "Spain"}, {"it", "Italy"},
	{"nl", "Netherlands"}, {"se", "Sweden"}, {"br", "Brazil"}, {"mx", "Mexico"}, {"jp", "Japan"}, {"kr", "South Korea"},
	{"id", "Indonesia"}, {"ph", "Philippines"}, {"ae", "United Arab Emirates"}, {"za", "South Africa"}, {"ng", "Nigeria"},
	{"tr", "Turkey"}, {"pk", "Pakistan"}, {"ar", "Argentina"}, {"sg", "Singapore"}, {"sa", "Saudi Arabia"}, {"eg", "Egypt"},
	{"no", "Norway"}, {"pl", "Poland"}, {"th", "Thailand"}, {"my", "Malaysia"}, {"nz", "New Zealand"}, {"hk", "Hong Kong"},
	{"tw", "Taiwan"}}

// spTop50 are Spotify's own "Top 50 - <country>" playlists (spotify_anon.py SP_TOP50).
var spTop50 = map[string]string{"global": "37i9dQZEVXbMDoHDwVN2tF", "us": "37i9dQZEVXbLRQDuF5jeBp", "gb": "37i9dQZEVXbLnolsZ8PSNw",
	"in": "37i9dQZEVXbLZ52XmnySJg", "ca": "37i9dQZEVXbKj23U1GF4IR", "au": "37i9dQZEVXbJPcfkRz0wJ0",
	"de": "37i9dQZEVXbJiZcmkrIHGU", "fr": "37i9dQZEVXbIPWwFssbupI", "es": "37i9dQZEVXbNFJfN1Vw8d9",
	"it": "37i9dQZEVXbIQnj7RRhdSX", "nl": "37i9dQZEVXbKCF6dqVpDkS", "se": "37i9dQZEVXbLoATJ81JYXz",
	"br": "37i9dQZEVXbMXbN3EUUhlg", "mx": "37i9dQZEVXbO3qyFxbkOE1", "jp": "37i9dQZEVXbKXQ4mDTEBXq",
	"kr": "37i9dQZEVXbNxXF4SkHj9F", "id": "37i9dQZEVXbObFQZ3JLcXt", "ph": "37i9dQZEVXbNBz9cRCSFkY",
	"ae": "37i9dQZEVXbM4UZuIrvHvA", "za": "37i9dQZEVXbMH2jvi6jvjk", "ng": "37i9dQZEVXbKY7jLzlJ11V",
	"tr": "37i9dQZEVXbIVYVBNw9D5K", "pk": "37i9dQZEVXbJkgIdfsJyTw", "ar": "37i9dQZEVXbMMy2roB9myp"}

// Regions lists the 34 Discover regions.
func Regions() []Region { return append([]Region(nil), regions...) }

func regionName(code string) string {
	for _, r := range regions {
		if r.Code == code {
			return r.Name
		}
	}
	return ""
}

// region normalises code; an unknown one is global.
func region(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if regionName(code) == "" {
		return "global"
	}
	return code
}

func appleSF(reg string) string {
	if reg == "global" {
		return "us"
	}
	return reg
}

// Genres lists Apple Music's genres for a region (Spotify has none).
func (c *Catalog) Genres(ctx context.Context, source, reg string) []Genre {
	if source != "apple" || c.Apple == nil {
		return []Genre{}
	}
	reg = region(reg)
	key := "genres|apple|" + reg
	if e, ok := cacheGet(c.Dir, key, c.now()); ok && len(e.Genres) > 0 {
		return e.Genres
	}
	var r struct {
		Data []struct {
			ID         string `json:"id"`
			Attributes struct {
				Name string `json:"name"`
			} `json:"attributes"`
		} `json:"data"`
	}
	cctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	if _, err := c.Apple.AMP(cctx, fmt.Sprintf("%s/v1/catalog/%s/genres", c.amp(), appleSF(reg)), &r); err != nil {
		return []Genre{}
	}
	out := []Genre{}
	for _, g := range r.Data {
		if g.ID != "" && g.Attributes.Name != "" && g.Attributes.Name != "Music" {
			out = append(out, Genre{g.ID, g.Attributes.Name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > 0 {
		cachePut(c.Dir, key, cacheEntry{At: c.now().Unix(), Genres: out}, c.now())
	}
	return out
}

// Discover returns the region's charts, cached 3 days per (source, region, genre). Empty results are never cached.
func (c *Catalog) Discover(ctx context.Context, source, reg, genreID string) DiscoverResult {
	reg = region(reg)
	if source != "apple" {
		source, genreID = "spotify", ""
	}
	key := strings.Join([]string{"discover", source, reg, genreID}, "|")
	if e, ok := cacheGet(c.Dir, key, c.now()); ok && e.Discover != nil {
		return *e.Discover
	}
	var res DiscoverResult
	var partial bool
	var err error
	if source == "spotify" {
		res, partial, err = c.spotifyDiscover(ctx, reg)
	} else {
		res, partial, err = c.appleDiscover(ctx, reg, genreID)
	}
	res.TopAlbums, res.TopPlaylists, res.GenrePlaylists = nz(res.TopAlbums), nz(res.TopPlaylists), nz(res.GenrePlaylists)
	if err != nil || len(res.TopAlbums)+len(res.TopPlaylists)+len(res.GenrePlaylists) == 0 {
		res.Error = "Discover is not available right now. Check your connection and try again."
		return res
	}
	if partial { // shown, but not kept for 3 days
		res.Error = "Some of Discover could not be loaded. Try again later."
		return res
	}
	res.CachedAt = c.now().UTC().Format("2006-01-02T15:04:05Z")
	cachePut(c.Dir, key, cacheEntry{At: c.now().Unix(), Discover: &res}, c.now())
	return res
}

func nz(r []CatalogRow) []CatalogRow {
	if r == nil {
		return []CatalogRow{}
	}
	return r
}

func (c *Catalog) spotifyDiscover(ctx context.Context, reg string) (DiscoverResult, bool, error) {
	if c.Spotify == nil {
		return DiscoverResult{}, false, fmt.Errorf("no Spotify")
	}
	name := regionName(reg)
	queries := []string{"Today's Top Hits", "Top 50 Global", "New Music Friday", "RapCaviar"}
	if reg != "global" {
		queries = append([]string{"Top 50 " + name, "Top Songs " + name, "Hot Hits " + name, "New Music Friday " + name, "Viral " + name}, queries...)
	}
	var chart struct {
		PlaylistV2 struct {
			Content struct {
				Items []struct {
					ItemV2 struct {
						Data struct {
							AlbumOfTrack struct {
								URI      string  `json:"uri"`
								Name     string  `json:"name"`
								Artists  spNames `json:"artists"`
								CoverArt spImg   `json:"coverArt"`
							} `json:"albumOfTrack"`
							Artists spNames `json:"artists"`
						} `json:"data"`
					} `json:"itemV2"`
				} `json:"items"`
			} `json:"content"`
		} `json:"playlistV2"`
	}
	var (
		wg       sync.WaitGroup
		chartErr error
		answers  = make([][]spPlaylistItem, len(queries))
		failed   = make([]bool, len(queries))
	)
	wg.Add(1 + len(queries))
	go func() {
		defer wg.Done()
		cctx, cancel := context.WithTimeout(ctx, lookupTimeout)
		defer cancel()
		chartErr = c.Spotify.Query(cctx, "fetchPlaylist", map[string]any{"uri": "spotify:playlist:" + chartID(reg),
			"offset": 0, "limit": 50, "enableWatchFeedEntrypoint": false}, &chart, meta.QueryOpts{})
	}()
	sem := make(chan struct{}, 4)
	for i, q := range queries {
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, err := c.spotifySearchRaw(ctx, q, 10)
			answers[i], failed[i] = r.SearchV2.Playlists.Items, err != nil
		}()
	}
	wg.Wait()
	ok, partial := chartErr == nil, chartErr != nil
	for _, f := range failed {
		ok = ok || !f
		partial = partial || f
	}
	if !ok {
		return DiscoverResult{}, false, chartErr
	}
	var res DiscoverResult
	seen := map[string]bool{}
	for _, it := range chart.PlaylistV2.Content.Items {
		al, d := it.ItemV2.Data.AlbumOfTrack, it.ItemV2.Data
		id := spID(al.URI)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		artists := al.Artists
		if len(artists.Items) == 0 {
			artists = d.Artists
		}
		name := al.Name
		if name == "" {
			name = "Unknown"
		}
		res.TopAlbums = append(res.TopAlbums, CatalogRow{Kind: "album", ID: id, Title: name, Artist: artists.join(),
			ArtURL: al.CoverArt.pick(640), URL: spotifyWeb + "/album/" + id})
	}
	seen = map[string]bool{}
	for _, items := range answers {
		for _, it := range items {
			p := it.Data
			id := spID(p.URI)
			if id == "" || seen[id] || p.OwnerV2.Data.Name != "Spotify" || p.Name == "" {
				continue
			}
			seen[id] = true
			var art string
			if len(p.Images.Items) > 0 {
				art = p.Images.Items[0].pick(640)
			}
			res.TopPlaylists = append(res.TopPlaylists, CatalogRow{Kind: "playlist", ID: id, Title: p.Name, Artist: "Spotify",
				ArtURL: art, URL: spotifyWeb + "/playlist/" + id})
		}
	}
	res.TopAlbums, res.TopPlaylists = capRows(res.TopAlbums, 40), capRows(res.TopPlaylists, 40)
	return res, partial, nil
}

// chartID is the region's Top 50 playlist; a region without one uses Global's.
func chartID(reg string) string {
	if id := spTop50[reg]; id != "" {
		return id
	}
	return spTop50["global"]
}

func capRows(r []CatalogRow, n int) []CatalogRow {
	if len(r) > n {
		return r[:n]
	}
	return r
}

type apCards struct {
	Data []struct {
		ID         string `json:"id"`
		Attributes struct {
			Name        string    `json:"name"`
			ArtistName  string    `json:"artistName"`
			CuratorName string    `json:"curatorName"`
			URL         string    `json:"url"`
			Artwork     apArtwork `json:"artwork"`
		} `json:"attributes"`
	} `json:"data"`
}

func (c *Catalog) cards(d apCards, kind, sf string) []CatalogRow {
	var out []CatalogRow
	for _, it := range d.Data {
		a := it.Attributes
		if it.ID == "" {
			continue
		}
		u := httpsOnly(a.URL)
		if u == "" {
			u = fmt.Sprintf("%s/%s/%s/%s", appleWeb, sf, kind, it.ID)
		}
		name := a.Name
		if name == "" {
			name = "Unknown"
		}
		who := a.ArtistName
		if who == "" {
			who = a.CuratorName
		}
		w := a.Artwork.Width
		if w <= 0 || w > 1000 {
			w = 600
		}
		out = append(out, CatalogRow{Kind: kind, ID: it.ID, Title: name, Artist: who, ArtURL: a.Artwork.url(w), URL: u})
	}
	return out
}

func (c *Catalog) appleDiscover(ctx context.Context, reg, genreID string) (DiscoverResult, bool, error) {
	if c.Apple == nil {
		return DiscoverResult{}, false, fmt.Errorf("no Apple")
	}
	sf := appleSF(reg)
	base := fmt.Sprintf("%s/v1/catalog/%s", c.amp(), sf)
	if !sfRe.MatchString(sf) || (genreID != "" && strings.Trim(genreID, "0123456789") != "") {
		return DiscoverResult{}, false, fmt.Errorf("bad region or genre")
	}
	var res DiscoverResult
	var albums struct {
		Results struct {
			Albums []apCards `json:"albums"`
		} `json:"results"`
	}
	u := base + "/charts?types=albums&limit=20"
	if genreID != "" {
		u += "&genre=" + genreID
	}
	actx, cancel := context.WithTimeout(ctx, lookupTimeout)
	_, err := c.Apple.AMP(actx, u, &albums)
	cancel()
	partial := err != nil // the playlists may still load
	if len(albums.Results.Albums) > 0 {
		res.TopAlbums = c.cards(albums.Results.Albums[0], "album", sf)
	}
	pctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	if genreID == "" {
		var pl struct {
			Results struct {
				Playlists []apCards `json:"playlists"`
			} `json:"results"`
		}
		if _, err := c.Apple.AMP(pctx, base+"/charts?types=playlists&limit=20", &pl); err != nil {
			partial = true
		} else if len(pl.Results.Playlists) > 0 {
			res.TopPlaylists = c.cards(pl.Results.Playlists[0], "playlist", sf)
		}
		return res, partial, nil
	}
	found := false
	for _, g := range c.Genres(ctx, "apple", reg) {
		if g.ID != genreID {
			continue
		}
		found = true
		var s struct {
			Results struct {
				Playlists apCards `json:"playlists"`
			} `json:"results"`
		}
		if _, err := c.Apple.AMP(pctx, base+"/search?types=playlists&limit=20&term="+url.QueryEscape(g.Name), &s); err != nil {
			partial = true
		} else {
			res.GenrePlaylists = c.cards(s.Results.Playlists, "playlist", sf)
		}
	}
	return res, partial || !found, nil
}
