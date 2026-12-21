package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

// TidalLane loads TIDAL links through the free gateway (/go/v1/free/tidal), which reads TIDAL's
// own catalogue: the free app has no TIDAL token of its own. Fetch is freelane.Client.TidalMeta.
type TidalLane struct {
	Fetch func(ctx context.Context, kind, id string) ([]byte, error)
}

type laneTrack struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Artists     []string `json:"artists"`
	Album       string   `json:"album"`
	AlbumID     string   `json:"album_id"`
	AlbumArtist string   `json:"album_artist"`
	ArtURL      string   `json:"artwork_url"`
	Date        string   `json:"date"`
	ISRC        string   `json:"isrc"`
	TrackNumber int      `json:"track_number"`
	DiscNumber  int      `json:"disc_number"`
	DurationMs  int      `json:"duration_ms"`
	Explicit    *bool    `json:"explicit"`
}

type laneRelease struct {
	Title       string      `json:"title"`
	Artist      string      `json:"artist"`
	ArtURL      string      `json:"artwork_url"`
	Date        string      `json:"date"`
	TotalTracks int         `json:"total_tracks"`
	Tracks      []laneTrack `json:"tracks"`
}

func (t TidalLane) Load(ctx context.Context, l links.Link) (Release, error) {
	r, err := t.load(ctx, l)
	return stampRelease(r, string(l.Kind)), err
}

func (t TidalLane) load(ctx context.Context, l links.Link) (Release, error) {
	kind := string(l.Kind)
	if l.Kind != links.Track && l.Kind != links.Album && l.Kind != links.Playlist {
		return Release{}, fmt.Errorf("this kind of TIDAL link is not supported; paste a track, album or playlist link")
	}
	if t.Fetch == nil {
		return Release{}, fmt.Errorf("tidal: sign in to load TIDAL links")
	}
	b, err := t.Fetch(ctx, kind, l.ID)
	if err != nil {
		return Release{}, err
	}
	return parseLane(b, links.Tidal, l)
}

// parseLane reads the gateway's whitelisted release shape (/go/v1/free/tidal and /go/v1/free/qobuz answer the same).
func parseLane(b []byte, svc links.Service, l links.Link) (Release, error) {
	kind := string(l.Kind)
	var d laneRelease
	if err := json.Unmarshal(b, &d); err != nil {
		return Release{}, fmt.Errorf("%s: unreadable answer", svc)
	}
	r := Release{Service: svc, Kind: l.Kind, Title: d.Title, Artist: d.Artist, ArtURL: httpsOnly(d.ArtURL),
		Date: datePart(d.Date)}
	for _, lt := range d.Tracks {
		if lt.Title == "" {
			continue
		}
		tr := laneToTrack(lt, svc)
		if l.Kind == links.Album && d.TotalTracks > 0 {
			tr.TrackTotal = d.TotalTracks
		}
		r.Tracks = append(r.Tracks, tr)
	}
	if len(r.Tracks) == 0 {
		return Release{}, fmt.Errorf("%s: no tracks in this %s", svc, kind)
	}
	if l.Kind == links.Track {
		one := r.Tracks[0]
		r.Title, r.Artist, r.ArtURL, r.Date = one.Title, one.Artist, one.ArtURL, one.ReleaseDate
	}
	if r.Artist == "" && l.Kind == links.Album {
		r.Artist = r.Tracks[0].AlbumArtist
	}
	return r, nil
}

func laneToTrack(d laneTrack, svc links.Service) Track {
	t := Track{Title: d.Title, Album: d.Album, AlbumID: d.AlbumID, ArtURL: httpsOnly(d.ArtURL),
		ReleaseDate: datePart(d.Date), TrackNumber: d.TrackNumber, DiscNumber: d.DiscNumber,
		DurationMs: d.DurationMs, Explicit: d.Explicit, Source: string(svc), AlbumArtist: d.AlbumArtist}
	if svc == links.Qobuz && qobuzTrackID.MatchString(d.ID) {
		t.QobuzID = d.ID // the exact edition, as the direct Qobuz loader keeps it
	}
	if svc == links.Tidal && tidalTrackID.MatchString(d.ID) {
		t.TidalID = d.ID
	}
	for _, a := range d.Artists {
		if a = strings.TrimSpace(a); a != "" {
			t.Artists = append(t.Artists, a)
		}
	}
	if len(t.Artists) > 0 {
		t.Artist = t.Artists[0]
	}
	if t.AlbumArtist == "" {
		t.AlbumArtist = t.Artist
	}
	if t.DiscNumber == 0 {
		t.DiscNumber = 1
	}
	if isrcRe.MatchString(d.ISRC) {
		t.ISRC = strings.ToUpper(d.ISRC)
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	return t
}
