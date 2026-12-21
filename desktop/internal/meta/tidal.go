package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

var tidalBase = "https://api.tidal.com"

const tidalCountry = "US"

type tidalArtist struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type tidalTrack struct {
	ID           json.Number   `json:"id"`
	Title        string        `json:"title"`
	Version      string        `json:"version"`
	ISRC         string        `json:"isrc"`
	Explicit     *bool         `json:"explicit"`
	Duration     int           `json:"duration"`
	TrackNumber  int           `json:"trackNumber"`
	VolumeNumber int           `json:"volumeNumber"`
	Artist       tidalArtist   `json:"artist"`
	Artists      []tidalArtist `json:"artists"`
	AudioModes   []string      `json:"audioModes"`
	Album        struct {
		ID          json.Number `json:"id"`
		Title       string      `json:"title"`
		Cover       string      `json:"cover"`
		ReleaseDate string      `json:"releaseDate"`
	} `json:"album"`
}

// tidalEntry is one list entry: an album track is the entry itself, a playlist
// entry wraps the track in Item.
type tidalEntry struct {
	Type string     `json:"type"`
	Item tidalTrack `json:"item"`
	tidalTrack
}

type tidalPage struct {
	Items []tidalEntry `json:"items"`
	Total int          `json:"totalNumberOfItems"`
}

type tidalHead struct {
	ID          json.Number   `json:"id"`
	UPC         string        `json:"upc"`
	TrackCount  int           `json:"numberOfTracks"`
	DiscCount   int           `json:"numberOfVolumes"`
	Title       string        `json:"title"`
	ReleaseDate string        `json:"releaseDate"`
	Cover       string        `json:"cover"`
	SquareImage string        `json:"squareImage"`
	Artists     []tidalArtist `json:"artists"`
	Artist      tidalArtist   `json:"artist"`
	Creator     tidalArtist   `json:"creator"`
}

// Tidal loads TIDAL links from the public web API. Token is the web player's
// public X-Tidal-Token; without one every load fails with a clear message.
type Tidal struct {
	HTTP  *http.Client
	Base  string // empty = the real API
	Token string
}

func (t Tidal) get(ctx context.Context, path string, v any) error {
	if t.Token == "" {
		return fmt.Errorf("tidal: no public web token configured")
	}
	c, base := t.HTTP, t.Base
	if c == nil {
		c = newClient()
	}
	if base == "" {
		base = tidalBase
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	hdr := http.Header{"X-Tidal-Token": {t.Token}}
	status, b, err := fetch(ctx, c, http.MethodGet, base+path+sep+"countryCode="+tidalCountry, hdr, nil)
	if err != nil {
		return fmt.Errorf("tidal: %w", err)
	}
	if status < 200 || status > 299 {
		return statusErr("tidal", status)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("tidal: unreadable answer: %w", err)
	}
	return nil
}

func tidalImage(uuid string) string {
	if uuid == "" {
		return ""
	}
	return "https://resources.tidal.com/images/" + strings.ReplaceAll(url.PathEscape(uuid), "-", "/") + "/1280x1280.jpg"
}

func (h tidalHead) mainArtist() string {
	if h.Artist.Name != "" {
		return h.Artist.Name
	}
	if len(h.Artists) > 0 {
		return h.Artists[0].Name
	}
	return h.Creator.Name
}

// Load implements Loader.
func (t Tidal) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := t.load(ctx, l)
	return stampRelease(r, string(l.Kind)), err
}

func (t Tidal) load(ctx context.Context, l links.Link) (Release, error) {
	id := url.PathEscape(l.ID)
	switch l.Kind {
	case links.Track:
		var tr tidalTrack
		if err := t.get(ctx, "/v1/tracks/"+id, &tr); err != nil {
			return Release{}, err
		}
		if tr.Title == "" {
			return Release{}, fmt.Errorf("tidal: no track in answer")
		}
		// the track object carries no release date: ask its album, best effort
		var ah tidalHead
		if aid := tr.Album.ID.String(); aid != "" && tr.Album.ReleaseDate == "" {
			if t.get(ctx, "/v1/albums/"+url.PathEscape(aid), &ah) == nil {
				tr.Album.ReleaseDate = ah.ReleaseDate
			}
		}
		out := tidalToTrack(tr, ah.mainArtist())
		return Release{Service: links.Tidal, Kind: links.Track, Title: out.Title, Artist: out.Artist,
			ArtURL: out.ArtURL, Date: out.ReleaseDate, Tracks: []Track{out}}, nil
	case links.Album:
		var h tidalHead
		if err := t.get(ctx, "/v1/albums/"+id, &h); err != nil {
			return Release{}, err
		}
		if h.Title == "" {
			return Release{}, fmt.Errorf("tidal: no album in answer")
		}
		raw, trunc, note := t.walk(ctx, "/v1/albums/"+id+"/tracks")
		r := Release{Service: links.Tidal, Kind: links.Album, Title: h.Title, Artist: h.mainArtist(),
			ArtURL: tidalImage(h.Cover), Date: h.ReleaseDate, Truncated: trunc, Note: note}
		for _, it := range raw {
			tr := it.tidalTrack
			if tr.Album.Title == "" {
				tr.Album.Title = h.Title
			}
			if tr.Album.Cover == "" {
				tr.Album.Cover = h.Cover
			}
			if tr.Album.ReleaseDate == "" {
				tr.Album.ReleaseDate = h.ReleaseDate
			}
			t := tidalToTrack(tr, h.mainArtist())
			t.AlbumID, t.UPC, t.TrackTotal, t.DiscTotal = h.ID.String(), h.UPC, h.TrackCount, h.DiscCount
			r.Tracks = append(r.Tracks, t)
		}
		return r, nil
	case links.Playlist:
		var h tidalHead
		if err := t.get(ctx, "/v1/playlists/"+id, &h); err != nil {
			return Release{}, err
		}
		raw, trunc, note := t.walk(ctx, "/v1/playlists/"+id+"/items")
		r := Release{Service: links.Tidal, Kind: links.Playlist, Title: h.Title, Artist: h.Creator.Name,
			ArtURL: tidalImage(h.SquareImage), Truncated: trunc, Note: note}
		for _, it := range raw {
			if it.Type != "" && it.Type != "track" {
				continue // videos
			}
			tr := it.Item
			if tr.Title == "" {
				continue
			}
			r.Tracks = append(r.Tracks, tidalToTrack(tr, ""))
		}
		return r, nil
	}
	return Release{}, fmt.Errorf("tidal: unsupported link kind %q", l.Kind)
}

func (t Tidal) walk(ctx context.Context, path string) ([]tidalEntry, bool, string) {
	return walkPages(func(off int) ([]tidalEntry, int, error) {
		var p tidalPage
		if err := t.get(ctx, fmt.Sprintf("%s?limit=100&offset=%d", path, off), &p); err != nil {
			return nil, 0, err
		}
		return p.Items, p.Total, nil
	}, func(r tidalEntry) string { return r.ID.String() + "/" + r.Item.ID.String() })
}

func tidalToTrack(d tidalTrack, albumArtist string) Track {
	t := Track{
		Title: d.Title, Version: d.Version, Artist: d.Artist.Name, Album: d.Album.Title,
		DurationMs: d.Duration * 1000, TrackNumber: d.TrackNumber, DiscNumber: d.VolumeNumber,
		Explicit: d.Explicit, Source: "tidal", ReleaseDate: datePart(d.Album.ReleaseDate),
		ArtURL: tidalImage(d.Album.Cover), AlbumID: d.Album.ID.String(), AudioTraits: d.AudioModes,
	}
	if id := d.ID.String(); tidalTrackID.MatchString(id) {
		t.TidalID = id // the exact recording the link names
	}
	for _, a := range d.Artists {
		if a.Name != "" {
			t.Artists = append(t.Artists, a.Name)
		}
	}
	if t.Artist == "" && len(t.Artists) > 0 {
		t.Artist = t.Artists[0]
	}
	if len(t.Artists) == 0 && t.Artist != "" {
		t.Artists = []string{t.Artist}
	}
	t.AlbumArtist = albumArtist
	if t.AlbumArtist == "" {
		t.AlbumArtist = t.Artist
	}
	if isrcRe.MatchString(d.ISRC) {
		t.ISRC = strings.ToUpper(d.ISRC)
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	return t
}
