// Package mylib reads the user's own library (C7 Task 6): Spotify with their
// sp_dc, Apple Music with their media-user-token. Ports of the public Antra
// spotify_library.py and apple_library.py. The credentials ride only on clients
// that refuse every host off the allow list (meta's guarded client, guard.go here).
package mylib

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// LibPlaylist is one library playlist; URL is a normal link or an apple-music:// pseudo-link.
type LibPlaylist struct {
	ID, Name, URL, ImageURL, Owner, Description string
	TrackCount                                  int
	Algorithmic                                 bool
}

// CatalogRowLite is one saved album.
type CatalogRowLite struct {
	ID, Name, URL, ImageURL, Artists string
	Year                             int
}

// LibArtist is one followed artist.
type LibArtist struct{ ID, Name, URL, ImageURL string }

type SpotifyLibrary struct {
	LikedCount int
	Playlists  []LibPlaylist
	Albums     []CatalogRowLite
	Artists    []LibArtist
}

// Spotify reads a Spotify user's library. S must be a user instance (SpDC set):
// meta sends the cookie and its bearer only through its host-guarded client.
type Spotify struct{ S *meta.Spotify }

const (
	pageLimit  = 50
	maxPages   = 200
	likedName  = "Liked Songs"
	spotifyWeb = "https://open.spotify.com"
)

var spAlgoNames = regexp.MustCompile(`(?i)daily mix|discover weekly|release radar|on repeat|repeat rewind|daily drive|made for you|radar|mix \d|mix\d|weekly discovery|time capsule|daylist`)

var libOpts = meta.QueryOpts{V1: true, ClientToken: true}

// Name validates the cookie (a refused one is meta.ErrSpotifyCookie) and returns the profile name, "" when unknown.
func (s Spotify) Name(ctx context.Context) (string, error) {
	var d struct {
		Me struct {
			Profile struct{ Name, Username string } `json:"profile"`
		} `json:"me"`
	}
	err := s.S.Query(ctx, "profileAttributes", map[string]any{}, &d, libOpts)
	if err == nil {
		return firstNonEmpty(d.Me.Profile.Name, d.Me.Profile.Username), nil
	}
	if errors.Is(err, meta.ErrSpotifyCookie) {
		return "", err
	}
	// shortcut: profileAttributes has no stored hash (healed from the bundle); when that fails the
	// library itself proves the cookie and the name stays empty. Store a hash if names go missing.
	if _, err := s.likedPage(ctx, 0, 1); err != nil {
		return "", err
	}
	return "", nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

type spImg struct {
	Sources []struct {
		URL string `json:"url"`
	} `json:"sources"`
}

func (i spImg) first() string {
	for _, s := range i.Sources {
		if strings.HasPrefix(s.URL, "https://") {
			return s.URL
		}
	}
	return ""
}

type spNamed struct {
	Items []*struct {
		Profile struct{ Name string } `json:"profile"`
		Name    string                `json:"name"`
	} `json:"items"`
}

func (n spNamed) names() []string {
	var out []string
	for _, a := range n.Items {
		if a != nil {
			if v := firstNonEmpty(a.Profile.Name, a.Name); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

type spLibItem struct {
	Typename string `json:"__typename"`
	URI      string `json:"uri"`
	Name     string `json:"name"`
	OwnerV2  struct {
		Data struct{ Username string } `json:"data"`
	} `json:"ownerV2"`
	Images struct {
		Items []spImg `json:"items"`
	} `json:"images"`
	Description string  `json:"description"`
	Artists     spNamed `json:"artists"`
	CoverArt    spImg   `json:"coverArt"`
	Date        struct {
		Year int `json:"year"`
	} `json:"date"`
	Profile struct{ Name string } `json:"profile"`
	Visuals struct {
		AvatarImage spImg `json:"avatarImage"`
	} `json:"visuals"`
	Content struct {
		TotalCount int `json:"totalCount"`
	} `json:"content"`
	ContentRoot struct {
		TotalCount int `json:"totalCount"`
	} `json:"contentRoot"`
	TotalItems     int `json:"totalItems"`
	NumberOfTracks int `json:"numberOfTracks"`
}

// libraryV3 pages one filter (and folder); visit gets every non-null item.
func (s Spotify) libraryV3(ctx context.Context, filter, folder string, visit func(spLibItem)) error {
	for p, off := 0, 0; p < maxPages; p, off = p+1, off+pageLimit {
		vars := map[string]any{"filters": []string{filter}, "order": nil, "textFilter": "",
			"features": []string{}, "limit": pageLimit, "offset": off}
		if filter == "Playlists" {
			vars["features"] = []string{"LIKED_SONGS", "YOUR_EPISODES"}
		}
		if folder != "" {
			vars["folderUri"] = folder
		}
		var d struct {
			Me struct {
				LibraryV3 struct {
					Items []*struct {
						Item struct {
							Data *spLibItem `json:"data"`
						} `json:"item"`
					} `json:"items"`
				} `json:"libraryV3"`
			} `json:"me"`
		}
		if err := s.S.Query(ctx, "libraryV3", vars, &d, libOpts); err != nil {
			return err
		}
		items := d.Me.LibraryV3.Items
		for _, el := range items {
			if el != nil && el.Item.Data != nil {
				visit(*el.Item.Data)
			}
		}
		if len(items) < pageLimit { // the raw count, null and folder rows included
			return nil
		}
	}
	return nil
}

// Library reads the Liked Songs count, playlists (folders descended), saved albums and followed artists.
func (s Spotify) Library(ctx context.Context) (SpotifyLibrary, error) {
	var lib SpotifyLibrary
	n, err := s.likedPage(ctx, 0, 1)
	if err != nil {
		return lib, err
	}
	lib.LikedCount = n.total
	seen := map[string]bool{}
	folders := []string{""}
	for len(folders) > 0 && len(folders) < 500 {
		f := folders[0]
		folders = folders[1:]
		err := s.libraryV3(ctx, "Playlists", f, func(it spLibItem) {
			if it.Typename == "Folder" || strings.Contains(it.URI, ":folder:") {
				if it.URI != "" && !seen[it.URI] {
					seen[it.URI] = true
					folders = append(folders, it.URI)
				}
				return
			}
			id, ok := strings.CutPrefix(it.URI, "spotify:playlist:")
			name := strings.TrimSpace(it.Name)
			if it.Typename != "Playlist" || !ok || id == "" || seen[id] || name == "" {
				return
			}
			seen[id] = true
			img := ""
			if len(it.Images.Items) > 0 {
				img = it.Images.Items[0].first()
			}
			owner := strings.TrimSpace(it.OwnerV2.Data.Username)
			lib.Playlists = append(lib.Playlists, LibPlaylist{ID: id, Name: name, URL: spotifyWeb + "/playlist/" + id,
				ImageURL: img, Owner: owner, Description: strings.TrimSpace(it.Description),
				TrackCount:  firstPositive(it.Content.TotalCount, it.ContentRoot.TotalCount, it.TotalItems, it.NumberOfTracks),
				Algorithmic: owner == "spotify" || spAlgoNames.MatchString(name)})
		})
		if err != nil && f == "" {
			return lib, err
		}
	}
	sortPlaylists(lib.Playlists)
	seenA := map[string]bool{}
	_ = s.libraryV3(ctx, "Albums", "", func(it spLibItem) { // a failed section stays empty, as the Python
		id, ok := strings.CutPrefix(it.URI, "spotify:album:")
		if it.Typename != "Album" || !ok || id == "" || seenA[id] || strings.TrimSpace(it.Name) == "" {
			return
		}
		seenA[id] = true
		lib.Albums = append(lib.Albums, CatalogRowLite{ID: id, Name: strings.TrimSpace(it.Name), URL: spotifyWeb + "/album/" + id,
			ImageURL: it.CoverArt.first(), Artists: strings.Join(it.Artists.names(), ", "), Year: it.Date.Year})
	})
	sort.SliceStable(lib.Albums, func(i, j int) bool { return strings.ToLower(lib.Albums[i].Name) < strings.ToLower(lib.Albums[j].Name) })
	seenR := map[string]bool{}
	_ = s.libraryV3(ctx, "Artists", "", func(it spLibItem) {
		id, ok := strings.CutPrefix(it.URI, "spotify:artist:")
		name := firstNonEmpty(it.Profile.Name, it.Name)
		if it.Typename != "Artist" || !ok || id == "" || seenR[id] || name == "" {
			return
		}
		seenR[id] = true
		lib.Artists = append(lib.Artists, LibArtist{ID: id, Name: name, URL: spotifyWeb + "/artist/" + id, ImageURL: it.Visuals.AvatarImage.first()})
	})
	sort.SliceStable(lib.Artists, func(i, j int) bool {
		return strings.ToLower(lib.Artists[i].Name) < strings.ToLower(lib.Artists[j].Name)
	})
	return lib, nil
}

func firstPositive(v ...int) int {
	for _, n := range v {
		if n > 0 {
			return n
		}
	}
	return 0
}

func sortPlaylists(p []LibPlaylist) {
	sort.SliceStable(p, func(i, j int) bool {
		if p[i].Algorithmic != p[j].Algorithmic {
			return p[i].Algorithmic
		}
		return strings.ToLower(p[i].Name) < strings.ToLower(p[j].Name)
	})
}

type spLiked struct {
	total int
	raw   int
	items []meta.Track
}

type spLikedTrack struct {
	URI     string  `json:"uri"`
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Artists spNamed `json:"artists"`
	Album   *struct {
		Name     string `json:"name"`
		CoverArt spImg  `json:"coverArt"`
		Date     struct {
			ISOString string `json:"isoString"`
			Year      int    `json:"year"`
		} `json:"date"`
	} `json:"albumOfTrack"`
	TrackDuration struct {
		TotalMilliseconds int `json:"totalMilliseconds"`
	} `json:"trackDuration"`
	Duration struct {
		TotalMilliseconds int `json:"totalMilliseconds"`
	} `json:"duration"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"externalIds"`
	ContentRating *struct {
		Label string `json:"label"`
	} `json:"contentRating"`
}

type spWrap struct {
	URI  string        `json:"_uri"`
	Data *spLikedTrack `json:"data"`
}

func (w *spWrap) track() *spLikedTrack {
	if w == nil || w.Data == nil {
		return nil
	}
	if w.Data.URI == "" {
		w.Data.URI = w.URI
	}
	return w.Data
}

var isrcRe = regexp.MustCompile(`^[A-Za-z]{2}[A-Za-z0-9]{3}\d{7}$`)

func (s Spotify) likedPage(ctx context.Context, off, lim int) (spLiked, error) {
	var d struct {
		Me struct {
			Library struct {
				Tracks *likedTracks `json:"tracks"`
			} `json:"library"`
			LibraryTracks *likedTracks `json:"libraryTracks"`
		} `json:"me"`
	}
	if err := s.S.Query(ctx, "fetchLibraryTracks", map[string]any{"offset": off, "limit": lim}, &d, libOpts); err != nil {
		return spLiked{}, err
	}
	lt := d.Me.Library.Tracks
	if lt == nil {
		lt = d.Me.LibraryTracks
	}
	if lt == nil {
		return spLiked{}, nil
	}
	out := spLiked{total: lt.TotalCount, raw: len(lt.Items)}
	for _, el := range lt.Items {
		if el == nil {
			continue
		}
		var t *spLikedTrack
		for _, w := range []*spWrap{el.Track, el.Item, el.ItemV2} {
			if t = w.track(); t != nil {
				break
			}
		}
		if t == nil || t.Name == "" || (t.URI != "" && !strings.HasPrefix(t.URI, "spotify:track:")) {
			continue // podcasts, local files, removed rows
		}
		id := firstNonEmpty(t.ID, strings.TrimPrefix(t.URI, "spotify:track:"))
		if id == "" {
			continue
		}
		tr := meta.Track{Title: t.Name, Artists: t.Artists.names(), SpotifyID: id, Source: "spotify",
			DurationMs: firstPositive(t.TrackDuration.TotalMilliseconds, t.Duration.TotalMilliseconds)}
		if len(tr.Artists) > 0 {
			tr.Artist = tr.Artists[0]
		}
		tr.AlbumArtist = tr.Artist
		if isrcRe.MatchString(t.ExternalIDs.ISRC) {
			tr.ISRC = strings.ToUpper(t.ExternalIDs.ISRC)
		}
		if t.Album != nil {
			tr.Album, tr.ArtURL = t.Album.Name, t.Album.CoverArt.first()
			tr.ReleaseDate = t.Album.Date.ISOString
			if len(tr.ReleaseDate) > 10 {
				tr.ReleaseDate = tr.ReleaseDate[:10]
			}
			if tr.ReleaseDate == "" && t.Album.Date.Year > 0 {
				tr.ReleaseDate = strconv.Itoa(t.Album.Date.Year)
			}
			if len(tr.ReleaseDate) >= 4 {
				tr.Year, _ = strconv.Atoi(tr.ReleaseDate[:4])
			}
		}
		if t.ContentRating != nil && t.ContentRating.Label != "" {
			v := strings.EqualFold(t.ContentRating.Label, "EXPLICIT")
			tr.Explicit = &v
		}
		out.items = append(out.items, tr)
	}
	return out, nil
}

type likedTracks struct {
	TotalCount int `json:"totalCount"`
	Items      []*struct {
		Track  *spWrap `json:"track"`
		Item   *spWrap `json:"item"`
		ItemV2 *spWrap `json:"itemV2"`
	} `json:"items"`
}

// Liked loads every Liked Song as a playlist release. progress gets (tracks so far, total).
// ISRCs the payload lacks are filled by the preview's enrich step, as for any link.
func (s Spotify) Liked(ctx context.Context, progress func(done, total int)) (meta.Release, error) {
	r := meta.Release{Service: links.Spotify, Kind: links.Playlist, Title: likedName}
	for p, off := 0, 0; ; p, off = p+1, off+pageLimit {
		if p == maxPages {
			r.Truncated, r.Note = true, fmt.Sprintf("stopped at %d pages", maxPages)
			break
		}
		pg, err := s.likedPage(ctx, off, pageLimit)
		if err != nil {
			if off == 0 {
				return meta.Release{}, err
			}
			r.Truncated, r.Note = true, "stopped early: "+err.Error()
			break
		}
		r.Tracks = append(r.Tracks, pg.items...)
		if progress != nil {
			progress(len(r.Tracks), pg.total)
		}
		if pg.raw < pageLimit {
			break
		}
	}
	return playlist(r), nil
}

// playlist stamps the playlist fields every track of a library list carries.
func playlist(r meta.Release) meta.Release {
	for i := range r.Tracks {
		t := &r.Tracks[i]
		t.Kind, t.PlaylistName, t.PlaylistOwner, t.PlaylistPosition = "playlist", r.Title, r.Artist, i+1
	}
	return r
}

// Load implements meta.Loader for the Liked Songs link.
func (s Spotify) Load(ctx context.Context, l links.Link) (meta.Release, error) {
	if l.Kind != links.Liked {
		return meta.Release{}, fmt.Errorf("spotify library: unsupported link kind %q", l.Kind)
	}
	r, err := s.Liked(ctx, nil)
	r.Link = l.Raw
	return r, err
}
