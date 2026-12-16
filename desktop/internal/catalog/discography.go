package catalog

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// DiscoGroup is one kind of release: album, single or compilation.
type DiscoGroup struct {
	Kind     string
	Releases []CatalogRow
}

// Discography is an artist's releases, grouped. Error is set when it could not be loaded.
type Discography struct {
	Name, ArtURL string
	Groups       []DiscoGroup
	Error        string
}

const maxDiscoPages = 40 // 50 groups a page: 2,000 releases is past any real artist

// Discography loads every release of one artist. service is "spotify" or "apple".
func (c *Catalog) Discography(ctx context.Context, service, artistID string) Discography {
	var rel []CatalogRow
	var d Discography
	var err error
	switch service {
	case "spotify":
		d.Name, d.ArtURL, rel, err = c.spotifyDisco(ctx, artistID)
	case "apple":
		d.Name, d.ArtURL, rel, err = c.appleDisco(ctx, artistID)
	default:
		err = fmt.Errorf("unknown service")
	}
	d.Groups = []DiscoGroup{}
	if err != nil {
		d.Error = "Could not load this artist's releases right now."
		return d
	}
	rel = collapse(rel, c.PreferExplicit)
	for _, k := range []string{"album", "single", "compilation"} {
		var g []CatalogRow
		for _, r := range rel {
			if r.Kind == k {
				g = append(g, r)
			}
		}
		if len(g) > 0 {
			d.Groups = append(d.Groups, DiscoGroup{Kind: k, Releases: g})
		}
	}
	return d
}

var (
	explicitTagRe = regexp.MustCompile(`\s*[(\[]\s*(explicit|clean|clean version|explicit version)\s*[)\]]|\s+-\s+(explicit|clean)$`)
	spaceRe       = regexp.MustCompile(`\s+`)
)

func normTitle(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(explicitTagRe.ReplaceAllString(strings.ToLower(s), ""), " "))
}

// collapse merges releases with the same normalised title and year (the clean/explicit
// pair), keeping the explicit one when preferExplicit, else the first seen. Order is kept.
func collapse(in []CatalogRow, preferExplicit bool) []CatalogRow {
	idx := map[string]int{}
	var out []CatalogRow
	for _, r := range in {
		k := r.Kind + "|" + normTitle(r.Title) + "|" + r.Year
		i, dup := idx[k]
		if !dup {
			idx[k] = len(out)
			out = append(out, r)
			continue
		}
		if preferExplicit && r.Explicit != nil && *r.Explicit && (out[i].Explicit == nil || !*out[i].Explicit) {
			out[i] = r
		}
	}
	return out
}

type spDisco struct {
	ArtistUnion struct {
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
		Visuals struct {
			AvatarImage spImg `json:"avatarImage"`
		} `json:"visuals"`
		Discography struct {
			All struct {
				TotalCount int `json:"totalCount"`
				Items      []struct {
					Releases struct {
						Items []struct {
							URI      string `json:"uri"`
							ID       string `json:"id"`
							Name     string `json:"name"`
							Type     string `json:"type"`
							CoverArt spImg  `json:"coverArt"`
							Date     struct {
								Year int `json:"year"`
							} `json:"date"`
						} `json:"items"`
					} `json:"releases"`
				} `json:"items"`
			} `json:"all"`
		} `json:"discography"`
	} `json:"artistUnion"`
}

func (c *Catalog) spotifyDisco(ctx context.Context, id string) (name, art string, rows []CatalogRow, err error) {
	if c.Spotify == nil || !spIDRe.MatchString(id) {
		return "", "", nil, fmt.Errorf("not a Spotify artist")
	}
	uri := "spotify:artist:" + id
	var ov spDisco
	octx, cancel := context.WithTimeout(ctx, lookupTimeout)
	if c.Spotify.Query(octx, "queryArtistOverview", map[string]any{"uri": uri, "locale": ""}, &ov, meta.QueryOpts{}) == nil {
		name, art = ov.ArtistUnion.Profile.Name, ov.ArtistUnion.Visuals.AvatarImage.pick(640)
	}
	cancel()
	seen, offset := map[string]bool{}, 0
	for page := 0; page < maxDiscoPages; page++ {
		var d spDisco
		pctx, cancel := context.WithTimeout(ctx, lookupTimeout)
		err = c.Spotify.Query(pctx, "queryArtistDiscographyAll", map[string]any{"uri": uri, "offset": offset, "limit": 50}, &d, meta.QueryOpts{})
		cancel()
		if err != nil {
			if page > 0 { // keep what loaded
				return name, art, rows, nil
			}
			return "", "", nil, err
		}
		all := d.ArtistUnion.Discography.All
		for _, g := range all.Items {
			for _, r := range g.Releases.Items {
				rid := r.ID
				if rid == "" {
					rid = spID(r.URI)
				}
				if !spIDRe.MatchString(rid) || seen[rid] {
					continue
				}
				seen[rid] = true
				title := r.Name
				if title == "" {
					title = "Unknown"
				}
				kind := map[string]string{"SINGLE": "single", "EP": "single", "COMPILATION": "compilation"}[strings.ToUpper(r.Type)]
				if kind == "" {
					kind = "album"
				}
				rows = append(rows, CatalogRow{Kind: kind, ID: rid, Title: title, Artist: name, Year: yearStr(r.Date.Year),
					ArtURL: r.CoverArt.pick(640), URL: spotifyWeb + "/album/" + rid})
			}
		}
		offset += len(all.Items)
		if len(all.Items) == 0 || (all.TotalCount > 0 && offset >= all.TotalCount) {
			break
		}
	}
	return name, art, rows, nil
}

type itLookup struct {
	Results []struct {
		WrapperType            string `json:"wrapperType"`
		ArtistName             string `json:"artistName"`
		CollectionID           int64  `json:"collectionId"`
		CollectionName         string `json:"collectionName"`
		ReleaseDate            string `json:"releaseDate"`
		ArtworkURL100          string `json:"artworkUrl100"`
		CollectionExplicitness string `json:"collectionExplicitness"`
	} `json:"results"`
}

func (c *Catalog) appleDisco(ctx context.Context, id string) (name, art string, rows []CatalogRow, err error) {
	if c.Apple == nil || strings.Trim(id, "0123456789") != "" || id == "" {
		return "", "", nil, fmt.Errorf("not an Apple Music artist")
	}
	sf := c.storefront()
	q := url.Values{"id": {id}, "entity": {"album"}, "limit": {"200"}, "country": {sf}}
	var r itLookup
	if err = c.getJSON(ctx, c.itunes()+"/lookup?"+q.Encode(), &r); err != nil {
		return "", "", nil, err
	}
	for _, it := range r.Results {
		switch it.WrapperType {
		case "artist":
			name = it.ArtistName
		case "collection":
			title, kind := it.CollectionName, "album"
			if t, ok := strings.CutSuffix(title, " - Single"); ok {
				title, kind = t, "single"
			} else if t, ok := strings.CutSuffix(title, " - EP"); ok {
				title, kind = t, "single"
			}
			if title == "" || it.CollectionID == 0 {
				continue
			}
			rows = append(rows, CatalogRow{Kind: kind, ID: fmt.Sprint(it.CollectionID), Title: title, Artist: it.ArtistName,
				Year: isoYear(it.ReleaseDate), ArtURL: itunesArt(it.ArtworkURL100),
				URL: fmt.Sprintf("%s/%s/album/%d", appleWeb, sf, it.CollectionID), Explicit: itExplicit(it.CollectionExplicitness)})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Year > rows[j].Year })
	artist := []CatalogRow{{ID: id}}
	c.fillArtistArt(ctx, artist)
	return name, artist[0].ArtURL, rows, nil
}
