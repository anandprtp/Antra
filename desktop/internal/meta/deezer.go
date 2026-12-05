package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var deezerBase = "https://api.deezer.com"

var (
	deezerPath = regexp.MustCompile(`^(?:/[a-z]{2})?/track/([0-9]{1,20})/?$`)
	isrcRe     = regexp.MustCompile(`^[A-Za-z0-9]{12}$`)
)

// ParseDeezerTrackLink returns the track id of a deezer.com track link.
func ParseDeezerTrackLink(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", false
	}
	if h := strings.ToLower(u.Hostname()); h != "deezer.com" && h != "www.deezer.com" {
		return "", false
	}
	m := deezerPath.FindStringSubmatch(u.Path)
	if m == nil {
		return "", false
	}
	return m[1], true
}

type deezerArtist struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

type deezerTrack struct {
	ID            json.Number    `json:"id"`
	Title         string         `json:"title"`
	TitleVersion  string         `json:"title_version"`
	ISRC          string         `json:"isrc"`
	Explicit      *bool          `json:"explicit_lyrics"`
	Duration      int            `json:"duration"`
	TrackPosition int            `json:"track_position"`
	DiskNumber    int            `json:"disk_number"`
	ReleaseDate   string         `json:"release_date"`
	Artist        deezerArtist   `json:"artist"`
	Contributors  []deezerArtist `json:"contributors"`
	Album         struct {
		Title       string       `json:"title"`
		ReleaseDate string       `json:"release_date"`
		Artist      deezerArtist `json:"artist"`
	} `json:"album"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// FetchDeezerTrack reads a track from Deezer's public API (no key).
func FetchDeezerTrack(ctx context.Context, id string) (Track, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, deezerBase+"/track/"+url.PathEscape(id), nil)
	if err != nil {
		return Track{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Track{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Track{}, fmt.Errorf("deezer: HTTP %d", resp.StatusCode)
	}
	var d deezerTrack
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4<<20)).Decode(&d); err != nil {
		return Track{}, err
	}
	if d.Error != nil {
		return Track{}, fmt.Errorf("deezer: %s", d.Error.Message)
	}
	if d.Title == "" {
		return Track{}, fmt.Errorf("deezer: no track in answer")
	}
	t := Track{
		Title: d.Title, Version: d.TitleVersion, Artist: d.Artist.Name,
		Album: d.Album.Title, DurationMs: d.Duration * 1000,
		TrackNumber: d.TrackPosition, DiscNumber: d.DiskNumber,
		DeezerID: d.ID.String(), Explicit: d.Explicit,
	}
	for _, c := range d.Contributors {
		if c.Name != "" {
			t.Artists = append(t.Artists, c.Name)
		}
	}
	if len(t.Artists) == 0 && t.Artist != "" {
		t.Artists = []string{t.Artist}
	}
	if t.Artist == "" && len(t.Artists) > 0 {
		t.Artist = t.Artists[0]
	}
	t.AlbumArtist = d.Album.Artist.Name
	if t.AlbumArtist == "" {
		t.AlbumArtist = t.Artist
	}
	if isrcRe.MatchString(d.ISRC) {
		t.ISRC = strings.ToUpper(d.ISRC)
	}
	t.ReleaseDate = d.Album.ReleaseDate
	if t.ReleaseDate == "" {
		t.ReleaseDate = d.ReleaseDate
	}
	if len(t.ReleaseDate) >= 4 {
		t.Year, _ = strconv.Atoi(t.ReleaseDate[:4])
	}
	return t, nil
}
