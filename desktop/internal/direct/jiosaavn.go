package direct

import (
	"context"
	"crypto/des"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// JioSaavn serves mp3 jobs (AAC 320 in an mp4, as the site's own player gets it).
// Ported from the Python app, minus the saavn.dev community fallback.
type JioSaavn struct {
	SearchURL string
	HTTP      *http.Client
}

func NewJioSaavn() *JioSaavn {
	return &JioSaavn{SearchURL: "https://www.jiosaavn.com/api.php", HTTP: newHTTP()}
}

func (s *JioSaavn) Name() string { return "jiosaavn" }

var (
	tagRE   = regexp.MustCompile(`<[^>]+>`)
	spaceRE = regexp.MustCompile(`\s+`)
	qualRE  = regexp.MustCompile(`_(?:12|48|96|160)\.(mp4|mp3|m4a)`)
)

func clean(s string) string {
	return strings.TrimSpace(spaceRE.ReplaceAllString(tagRE.ReplaceAllString(html.UnescapeString(s), " "), " "))
}

// decryptSaavn undoes the site's DES-ECB (key 38346591, PKCS#5) wrapping of media URLs.
func decryptSaavn(enc string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(enc))
	if err != nil {
		return "", err
	}
	blk, _ := des.NewCipher([]byte("38346591"))
	if len(raw) == 0 || len(raw)%8 != 0 {
		return "", errors.New("jiosaavn: bad ciphertext length")
	}
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i += 8 {
		blk.Decrypt(out[i:i+8], raw[i:i+8])
	}
	if n := int(out[len(out)-1]); n >= 1 && n <= 8 && n <= len(out) { // the Python also tolerates NUL padding
		out = out[:len(out)-n]
	} else {
		out = []byte(strings.TrimRight(string(out), "\x00"))
	}
	return strings.TrimSpace(string(out)), nil
}

// saavnMediaURL forces https and the 320 kbps variant.
func saavnMediaURL(u string) string {
	u = strings.Replace(u, "http://", "https://", 1)
	return qualRE.ReplaceAllString(u, "_320.$1")
}

type saavnItem struct {
	ID, Title, Subtitle string
	MoreInfo            struct {
		Duration          any    `json:"duration"`
		EncryptedMediaURL string `json:"encrypted_media_url"`
		ArtistMap         struct {
			Primary []struct{ Name string } `json:"primary_artists"`
		} `json:"artistMap"`
	} `json:"more_info"`
}

func (s *JioSaavn) query(ctx context.Context, q string) ([]saavnItem, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	v := url.Values{"__call": {"search.getResults"}, "_format": {"json"}, "_marker": {"0"}, "api_version": {"4"}, "ctx": {"web6dot0"}, "n": {"10"}, "q": {q}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.SearchURL+"?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", webUA)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("jiosaavn: HTTP %d", resp.StatusCode)
	}
	var out struct{ Results []saavnItem }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, nil // not JSON: no results, the ladder moves on
	}
	return out.Results, nil
}

func (s *JioSaavn) Search(ctx context.Context, t meta.Track, f format.Format) ([]Result, error) {
	if f != format.MP3 {
		return nil, fmt.Errorf("jiosaavn: not used for %s (mp3 only)", f)
	}
	var items []saavnItem
	for _, q := range []string{strings.TrimSpace(t.Title + " " + t.Artist), t.Title} {
		var err error
		if items, err = s.query(ctx, q); err != nil {
			return nil, err
		}
		if len(items) > 0 {
			break
		}
	}
	var out []Result
	for _, it := range items {
		if it.ID == "" || it.MoreInfo.EncryptedMediaURL == "" {
			continue
		}
		r := Result{Source: "jiosaavn", ID: it.ID, Kbps: 320, Extra: map[string]string{"enc": it.MoreInfo.EncryptedMediaURL}}
		r.Title = clean(it.Title)
		for _, a := range it.MoreInfo.ArtistMap.Primary {
			r.Artists = append(r.Artists, clean(a.Name))
		}
		if len(r.Artists) == 0 { // "A, B - Album": the artists are before the dash
			sub, _, _ := strings.Cut(clean(it.Subtitle), " - ")
			for _, a := range regexp.MustCompile(`(?i),|&| feat\. | ft\. `).Split(sub, -1) {
				if a = strings.TrimSpace(a); a != "" {
					r.Artists = append(r.Artists, a)
				}
			}
		}
		switch d := it.MoreInfo.Duration.(type) { // a string, a number or ""
		case string:
			if n, err := strconv.ParseFloat(d, 64); err == nil && n > 0 {
				r.DurationMs = int(n * 1000)
			}
		case float64:
			r.DurationMs = int(d * 1000)
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *JioSaavn) Open(ctx context.Context, r Result, from int64) (*freelane.Stream, error) {
	u, err := decryptSaavn(r.Extra["enc"])
	if err != nil || u == "" {
		return nil, fmt.Errorf("jiosaavn: cannot read the media url: %v", err)
	}
	return getRange(ctx, s.HTTP, saavnMediaURL(u), from)
}
