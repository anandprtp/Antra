package freelane

import (
	"context"
	"errors"
	"fmt"

	"encoding/json"
	"io"

	"net/http"
	"net/url"

	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

var (
	ErrNotAvailable = errors.New("free lane: not available from this source")
	ErrBadRange     = errors.New("free lane: range not satisfiable")
	ErrNoISRC       = errors.New("free lane: track has no valid ISRC")
)

// BadRangeError is the 416 answer; errors.Is(err, ErrBadRange) matches it.
type BadRangeError struct{ Size int64 }

func (e *BadRangeError) Error() string        { return fmt.Sprintf("%v (size %d)", ErrBadRange, e.Size) }
func (e *BadRangeError) Is(target error) bool { return target == ErrBadRange }

// IDs are the per-source ids of one track; empty means the source does not have it. Quality is the best master
// each source reported ("tidal", "qobuz", "amazon"); a source missing from it is unknown.
type IDs struct {
	Deezer, Tidal, ASIN, Apple, Qobuz string
	Quality                           map[string]Master
}

// Master is a source's best master for a track.
type Master struct {
	Bits int `json:"bit_depth"`
	Rate int `json:"sample_rate"` // Hz
}

// qualities and id shapes the free gateway accepts per service (go_free.FREE_MIRRORS, _ID_RE).
var (
	freeQualities = map[string][]string{
		"deezer": {"", "lossless", "mp3"},
		"tidal":  {"", "lossless", "hires", "aac"},
		"amazon": {"", "hires", "lossless", "opus"},
		"apple":  {"", "lossless", "aac"},
		"qobuz":  {"", "hires", "lossless", "mp3"},
	}
	numID  = regexp.MustCompile(`^[0-9]{1,20}$`)
	asinID = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	isrcRe = regexp.MustCompile(`^[A-Z0-9]{12}$`)
)

// cut200 keeps the gateway's 200-byte limit on a rune boundary.
func cut200(v string) string {
	if len(v) <= 200 {
		return v
	}
	n := 200
	for n > 0 && !utf8.RuneStart(v[n]) {
		n--
	}
	return v[:n]
}

// IDs asks the gateway which sources have the track (matched by ISRC, then title/artist).
func (c *Client) IDs(ctx context.Context, t meta.Track, withApple bool) (IDs, error) {
	isrc := strings.ToUpper(strings.TrimSpace(t.ISRC))
	if !isrcRe.MatchString(isrc) {
		return IDs{}, ErrNoISRC
	}
	q := url.Values{}
	q.Set("isrc", isrc)
	q.Set("title", cut200(t.Title))
	q.Set("artist", cut200(t.Artist))
	q.Set("duration_ms", strconv.Itoa(t.DurationMs))
	if withApple {
		q.Set("with", "apple")
	}
	resp, err := c.Do(ctx, "GET", "/go/v1/free/ids?"+q.Encode(), nil, nil)
	if err != nil {
		return IDs{}, err
	}
	if resp.StatusCode != 200 {
		return IDs{}, statusErr(resp)
	}
	defer resp.Body.Close()
	var v struct {
		Deezer, Tidal, ASIN, Apple, Qobuz *string
		Quality                           map[string]*Master
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v); err != nil {
		return IDs{}, err
	}
	var masters map[string]Master
	for k, m := range v.Quality {
		if m != nil && m.Bits >= 8 && m.Bits <= 32 && m.Rate >= 0 && m.Rate <= 768000 {
			if masters == nil {
				masters = map[string]Master{}
			}
			masters[k] = *m
		}
	}
	s := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return IDs{s(v.Deezer), s(v.Tidal), s(v.ASIN), s(v.Apple), s(v.Qobuz), masters}, nil
}

// Lyrics asks the gateway for Apple/Deezer lyrics. A track without a valid ISRC gets empty
// with no call (the gateway answers 400), and a 400/404 is empty, not an error.
func (c *Client) Lyrics(ctx context.Context, t meta.Track) (plain, synced string, err error) {
	isrc := strings.ToUpper(strings.TrimSpace(t.ISRC))
	if !isrcRe.MatchString(isrc) {
		return "", "", nil
	}
	q := url.Values{}
	q.Set("isrc", isrc)
	if numID.MatchString(t.DeezerID) {
		q.Set("deezer_id", t.DeezerID)
	}
	q.Set("title", cut200(t.Title))
	q.Set("artist", cut200(t.Artist))
	q.Set("album", cut200(t.Album))
	q.Set("duration_ms", strconv.Itoa(t.DurationMs))
	resp, err := c.Do(ctx, "GET", "/go/v1/free/lyrics?"+q.Encode(), nil, nil)
	if err != nil {
		return "", "", err
	}
	switch resp.StatusCode {
	case 200:
	case 400, 404:
		resp.Body.Close()
		return "", "", nil
	default:
		return "", "", statusErr(resp)
	}
	defer resp.Body.Close()
	var v struct {
		Lines []struct {
			T    float64
			Text string
		}
		Plain string
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&v); err != nil {
		return "", "", err
	}
	ls := make([]lyrics.Line, 0, len(v.Lines))
	for _, l := range v.Lines {
		ls = append(ls, lyrics.Line{Ms: int(l.T), Text: l.Text})
	}
	derived, synced := lyrics.LinesToLRC(ls)
	if plain = strings.TrimSpace(v.Plain); plain == "" {
		plain = derived
	}
	return plain, synced, nil
}

// Stream is an open audio response. The caller closes Body, which frees the account's one stream slot.
type Stream struct {
	Body        io.ReadCloser
	Status      int
	ContentType string
	Total       int64 // whole file size, -1 if unknown
	Start       int64 // offset Body begins at (0 when the server ignored the Range)
}

// OpenStream starts (or resumes at from) a stream. A 200 reply to a ranged request gives Start 0.
func (c *Client) OpenStream(ctx context.Context, service, id, quality string, from int64) (*Stream, error) {
	ok := false
	for _, q := range freeQualities[service] {
		ok = ok || q == quality
	}
	if re := map[bool]*regexp.Regexp{true: asinID, false: numID}[service == "amazon"]; !ok || !re.MatchString(id) || from < 0 {
		return nil, ErrBadPath
	}
	p := "/go/v1/free/stream/" + service + "/" + id
	if quality != "" {
		p += "?" + url.Values{"quality": {quality}}.Encode()
	}
	var hdr http.Header
	if from > 0 {
		hdr = http.Header{"Range": {"bytes=" + strconv.FormatInt(from, 10) + "-"}}
	}
	resp, err := c.Do(ctx, "GET", p, nil, hdr)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case 200, 206:
	case 404, 409:
		resp.Body.Close()
		return nil, ErrNotAvailable
	case 416:
		resp.Body.Close()
		var size int64
		fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes */%d", &size)
		return nil, &BadRangeError{Size: size}
	default:
		return nil, statusErr(resp)
	}
	st := &Stream{Body: resp.Body, Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), Total: resp.ContentLength}
	if resp.StatusCode == 206 {
		var a, b, n int64
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &n); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("free lane: bad Content-Range %q", resp.Header.Get("Content-Range"))
		}
		st.Start, st.Total = a, n
	}
	return st, nil
}

// QobuzMeta fetches a Qobuz track, album or playlist through the gateway's Qobuz mirror, which walks its
// accounts' regions; the app uses it when Qobuz's public API refuses the link. A 404 reads "not found".
func (c *Client) QobuzMeta(ctx context.Context, kind, id string) ([]byte, error) {
	re := qobuzMetaID[kind]
	if re == nil || !re.MatchString(id) {
		return nil, fmt.Errorf("free lane: bad Qobuz %s id", kind)
	}
	return c.laneMeta(ctx, "qobuz", kind, id)
}

var qobuzMetaID = map[string]*regexp.Regexp{
	"track":    numID,
	"album":    regexp.MustCompile(`^[0-9A-Za-z]{1,40}$`),
	"playlist": numID,
}

var tidalMetaID = map[string]*regexp.Regexp{
	"track":    numID,
	"album":    numID,
	"playlist": regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
}

// TidalMeta fetches a TIDAL track, album or playlist through the gateway (the free app has no TIDAL
// token of its own). It returns the gateway's JSON; meta.TidalLane parses it. A 404 reads "not found".
func (c *Client) TidalMeta(ctx context.Context, kind, id string) ([]byte, error) {
	re := tidalMetaID[kind]
	if re == nil || !re.MatchString(id) {
		return nil, fmt.Errorf("free lane: bad TIDAL %s id", kind)
	}
	return c.laneMeta(ctx, "tidal", kind, id)
}

func (c *Client) laneMeta(ctx context.Context, svc, kind, id string) ([]byte, error) {
	resp, err := c.Do(ctx, "GET", "/go/v1/free/"+svc+"/"+kind+"/"+id, nil, nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, map[string]error{"tidal": errors.New("tidal: not found on TIDAL"),
			"qobuz": errors.New("qobuz: not found on Qobuz")}[svc]
	}
	if resp.StatusCode != 200 {
		return nil, statusErr(resp)
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}
