// Package availability reports where an album can be played: Spotify per
// market (partner-API playability, as antra/core/availability.py), Deezer per
// country (intersection vs union of the tracks' available_countries).
package availability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

var ErrUnsupported = errors.New("album availability works with Spotify and Deezer album links only")

type CountryState struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	State string `json:"state"` // ok | warn | muted | missing
}

type Availability struct {
	Title     string         `json:"title"`
	Artist    string         `json:"artist"`
	Label     string         `json:"label"`
	UPC       string         `json:"upc"`
	ArtURL    string         `json:"artUrl"`
	Countries []CountryState `json:"countries"`
	Notes     []string       `json:"notes"`
}

// SpAlbum is the part of Spotify's getAlbum answer this package reads.
type SpAlbum struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Artists struct {
		Items []struct {
			Profile struct {
				Name string `json:"name"`
			} `json:"profile"`
		} `json:"items"`
	} `json:"artists"`
	CoverArt struct {
		Sources []struct {
			URL           string `json:"url"`
			Width, Height int
		} `json:"sources"`
	} `json:"coverArt"`
	Playability struct {
		Playable *bool `json:"playable"`
	} `json:"playability"`
	TracksV2 struct {
		Items []struct {
			Track *struct {
				Playability struct {
					Playable *bool `json:"playable"`
				} `json:"playability"`
			} `json:"track"`
		} `json:"items"`
	} `json:"tracksV2"`
}

// Client holds the seams; the zero value talks to the real services.
type Client struct {
	HTTP       *http.Client                                                  // nil = meta.Client()
	SpotifyWeb string                                                        // "" = https://open.spotify.com
	DeezerAPI  string                                                        // "" = https://api.deezer.com
	Album      func(ctx context.Context, id, market string) (SpAlbum, error) // nil = anonymous getAlbum
	Markets    []string                                                      // nil = Spotify's markets
	Sleep      func(ctx context.Context, d time.Duration) error
}

const (
	lookupTimeout = 15 * time.Second // per request
	totalTimeout  = 2 * time.Minute  // ~180 market probes or a long Deezer album
	maxJSON       = 8 << 20
	maxHTML       = 4 << 20
	ua            = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36"
)

// Lookup answers for a Spotify or Deezer album link.
func Lookup(ctx context.Context, link string) (Availability, error) {
	return Client{}.Lookup(ctx, link)
}

func (c Client) Lookup(ctx context.Context, link string) (Availability, error) {
	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()
	l, err := links.Parse(link)
	if err != nil {
		return Availability{}, ErrUnsupported
	}
	if l.Note == "short link" && (l.Service == links.Spotify || l.Service == links.Deezer) {
		if l, err = links.Resolve(ctx, c.client(), l); err != nil {
			return Availability{}, err
		}
	}
	if l.Kind != links.Album || l.ID == "" {
		return Availability{}, ErrUnsupported
	}
	switch l.Service {
	case links.Spotify:
		return c.spotify(ctx, l.ID)
	case links.Deezer:
		return c.deezer(ctx, l.ID)
	}
	return Availability{}, ErrUnsupported
}

func (c Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return meta.Client()
}

func (c Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type statusErr struct {
	code       int
	retryAfter string
}

func (e statusErr) Error() string { return fmt.Sprintf("HTTP %d", e.code) }

// retry runs fn up to 3 times, as the Python did: a 429 waits Retry-After
// (capped at 5 s) or base429+attempt; other errors wait baseErr+attempt, or are
// not retried when baseErr is 0.
func (c Client) retry(ctx context.Context, base429, baseErr float64, fn func() error) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if err = fn(); err == nil || attempt == 2 {
			return err
		}
		var se statusErr
		is429 := (errors.As(err, &se) && se.code == 429) || strings.Contains(err.Error(), "HTTP 429")
		base := base429
		if !is429 {
			if baseErr == 0 {
				return err
			}
			base = baseErr
		}
		wait := time.Duration((base + float64(attempt)) * float64(time.Second))
		if s, e := strconv.Atoi(strings.TrimSpace(se.retryAfter)); is429 && e == nil && s >= 0 {
			wait = time.Duration(s) * time.Second
		}
		if err := c.sleep(ctx, min(wait, 5*time.Second)); err != nil {
			return err
		}
	}
	return err
}

// get fetches an https URL with a body cap and a 15 s deadline.
func (c Client) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, errors.New("availability: https only")
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, statusErr{resp.StatusCode, resp.Header.Get("Retry-After")}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("availability: answer too large")
	}
	return b, err
}

// --- Spotify ---

var allowedRe = regexp.MustCompile(`(?i)<meta\s+(?:property|name)="(?:og:|music:)?restrictions:country:allowed"\s+content="([^"]+)"`)

func spotifyState(a SpAlbum) string {
	var known, playable int
	for _, it := range a.TracksV2.Items {
		if it.Track == nil || it.Track.Playability.Playable == nil {
			continue
		}
		known++
		if *it.Track.Playability.Playable {
			playable++
		}
	}
	switch {
	case known > 0 && playable == known:
		return "ok"
	case playable > 0:
		return "warn"
	case known == 0 && a.Playability.Playable != nil && *a.Playability.Playable:
		return "ok"
	}
	return "muted"
}

func (c Client) spotify(ctx context.Context, id string) (Availability, error) {
	album := c.Album
	if album == nil {
		sp := &meta.Spotify{} // one anonymous instance: its token is shared by every probe
		album = func(ctx context.Context, id, market string) (SpAlbum, error) {
			var d struct {
				AlbumUnion SpAlbum `json:"albumUnion"`
			}
			err := sp.Query(ctx, "getAlbum", map[string]any{"uri": "spotify:album:" + id, "locale": "",
				"offset": 0, "limit": 300, "market": market}, &d, meta.QueryOpts{})
			return d.AlbumUnion, err
		}
	}
	markets := c.Markets
	if markets == nil {
		markets = spotifyMarkets
	}
	type res struct {
		a   SpAlbum
		err error
	}
	results := make([]res, len(markets))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 24)
	for i, m := range markets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r := &results[i]
			r.err = c.retry(ctx, 0.75, 0.5, func() error {
				pctx, cancel := context.WithTimeout(ctx, lookupTimeout)
				defer cancel()
				var e error
				r.a, e = album(pctx, id, m)
				return e
			})
		}()
	}
	wg.Wait()

	var html []string
	if b, err := c.get(ctx, orDefault(c.SpotifyWeb, "https://open.spotify.com")+"/album/"+id, maxHTML); err == nil {
		if m := allowedRe.FindSubmatch(b); m != nil {
			for _, p := range strings.FieldsFunc(string(m[1]), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
				if p = strings.ToUpper(p); len(p) == 2 {
					html = append(html, p)
				}
			}
		}
	}

	var out Availability
	head := -1
	state := map[string]string{}
	failed, ok := 0, 0
	for i, m := range markets {
		if results[i].err != nil {
			state[m] = "missing"
			failed++
			continue
		}
		state[m] = spotifyState(results[i].a)
		if state[m] != "muted" {
			ok++
		}
		if head < 0 || m == "US" {
			head = i
		}
	}
	if head < 0 {
		return Availability{}, fmt.Errorf("spotify did not answer for this album: %w", results[0].err)
	}
	out.Notes = append(out.Notes, "Spotify coverage is checked market by market through track playability.")
	if ok == 0 && len(html) > 0 {
		allowed := map[string]bool{}
		for _, h := range html {
			allowed[h] = true
		}
		for _, m := range markets {
			state[m] = "muted"
			if allowed[m] {
				state[m] = "ok"
			}
		}
		out.Notes = []string{"Every market probe said unavailable, so the country list on Spotify's public album page was used instead."}
	} else if failed > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d market probes did not answer and are shown as unknown.", failed))
	}
	a := results[head].a
	out.Title, out.Label = a.Name, a.Label
	var names []string
	for _, it := range a.Artists.Items {
		if it.Profile.Name != "" {
			names = append(names, it.Profile.Name)
		}
	}
	out.Artist = strings.Join(names, ", ")
	best := -1
	for _, s := range a.CoverArt.Sources {
		if s.Width*s.Height > best && strings.HasPrefix(s.URL, "https://") {
			best, out.ArtURL = s.Width*s.Height, s.URL
		}
	}
	out.Countries = countries(state)
	return out, nil
}

// --- Deezer ---

type dzErr struct {
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c Client) dzGet(ctx context.Context, path string, v any) error {
	return c.retry(ctx, 1.5, 0, func() error {
		b, err := c.get(ctx, orDefault(c.DeezerAPI, "https://api.deezer.com")+path, maxJSON)
		if err != nil {
			return err
		}
		var q dzErr
		if json.Unmarshal(b, &q) == nil && q.Error != nil && q.Error.Code == 4 {
			return statusErr{429, ""} // Deezer's quota answer is HTTP 200 with error code 4
		}
		return json.Unmarshal(b, v)
	})
}

func (c Client) deezer(ctx context.Context, id string) (Availability, error) {
	var al struct {
		dzErr
		Title, Label, UPC string
		CoverXL           string `json:"cover_xl"`
		CoverBig          string `json:"cover_big"`
		Artist            struct{ Name string }
	}
	if err := c.dzGet(ctx, "/album/"+id, &al); err != nil {
		return Availability{}, fmt.Errorf("deezer: %w", err)
	}
	if al.Error != nil {
		return Availability{}, fmt.Errorf("deezer: %s", al.Error.Message)
	}
	// The album answer embeds at most 25 tracks (BUG-DZ-1), so walk the track list.
	var ids []int64
	for page := 0; page < 60; page++ {
		var tp struct {
			Data  []struct{ ID int64 }
			Total int
		}
		if err := c.dzGet(ctx, fmt.Sprintf("/album/%s/tracks?limit=100&index=%d", id, len(ids)), &tp); err != nil {
			return Availability{}, fmt.Errorf("deezer: %w", err)
		}
		for _, t := range tp.Data {
			ids = append(ids, t.ID)
		}
		if len(tp.Data) == 0 || len(ids) >= tp.Total {
			break
		}
	}
	if len(ids) == 0 {
		return Availability{}, errors.New("deezer: the album has no tracks")
	}
	// Sequential, as the Python: Deezer allows about 50 requests per 5 s.
	sets := make([]map[string]bool, len(ids))
	unknown, skipped := 0, 0
	for i, tid := range ids {
		var tr struct {
			dzErr
			Countries []string `json:"available_countries"`
		}
		if err := c.dzGet(ctx, fmt.Sprintf("/track/%d", tid), &tr); err != nil {
			if ctx.Err() != nil {
				return Availability{}, ctx.Err()
			}
			unknown++ // no answer (quota or 429 after retries, transport): the result is incomplete
			continue
		}
		if tr.Error != nil {
			skipped++ // a definite "no data" (e.g. 800): left out of the intersection, as the Python did
			continue
		}
		s := map[string]bool{}
		for _, cc := range tr.Countries {
			s[strings.ToUpper(cc)] = true
		}
		sets[i] = s
	}
	union, count, n := map[string]bool{}, map[string]int{}, 0
	for _, s := range sets {
		if s == nil {
			continue
		}
		n++
		for cc := range s {
			union[cc] = true
			count[cc]++
		}
	}
	if n == 0 {
		return Availability{}, errors.New("deezer: track availability could not be loaded for this album")
	}
	state := map[string]string{}
	for cc := range union {
		state[cc] = "warn"
		if count[cc] == n && unknown == 0 { // an unanswered track never lets a country claim the whole album
			state[cc] = "ok"
		}
	}
	out := Availability{Title: al.Title, Artist: al.Artist.Name, Label: al.Label, UPC: al.UPC,
		Notes:     []string{"Deezer lists countries per track: green is the whole album, amber only some tracks."},
		Countries: countries(state)}
	for _, u := range []string{al.CoverXL, al.CoverBig} {
		if strings.HasPrefix(u, "https://") {
			out.ArtURL = u
			break
		}
	}
	if skipped > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d of %d tracks have no country data on Deezer and were left out.", skipped, len(ids)))
	}
	if unknown > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("This answer is incomplete: Deezer did not answer for %d of %d tracks, so no country is shown as having the whole album.", unknown, len(ids)))
	}
	return out, nil
}

func countries(state map[string]string) []CountryState {
	out := make([]CountryState, 0, len(state))
	for cc, s := range state {
		name := countryNames[cc]
		if name == "" {
			name = isoNames[cc]
		}
		if name == "" {
			name = cc
		}
		out = append(out, CountryState{Code: cc, Name: name, State: s})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
