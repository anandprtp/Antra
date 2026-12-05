package direct

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// MinFLACBytes: a NetEase FLAC smaller than this is a clip or an error page. The job checks it
// after the fetch (with the fLaC magic); this package only serves the bytes.
const MinFLACBytes = 200000

const neDurationTolMs = 8000

// NetEase is flac.music.hi.cn's NetEase ("wyy") backend. Lossless jobs ask for FLAC, mp3 jobs for MP3 320.
type NetEase struct {
	APIURL string
	HTTP   *http.Client
}

func NewNetEase() *NetEase {
	return &NetEase{APIURL: "https://flac.music.hi.cn/ajax.php", HTTP: newHTTP()}
}

func (n *NetEase) Name() string { return "netease" }

type neResp struct {
	Code any `json:"code"`
	Data struct {
		List []neItem `json:"list"`
		URL  string   `json:"url"`
	} `json:"data"`
}

type neItem struct {
	ID        any `json:"id"`
	Name      string
	Artist    string
	Duration  any
	Time      any
	Sign      any
	AlbumName string `json:"album_name"`
	Minfo     []struct {
		Format  string
		Bitrate any
	}
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// post sends a form to act; an unreadable or non-OK answer is (nil, nil): the site is flaky and
// the ladder just moves on. Only transport failures are errors.
func (n *NetEase) post(ctx context.Context, act string, form url.Values) (*neResp, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.APIURL+"?act="+act, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Antra/1.0")
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out neResp
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out) != nil || str(out.Code) != "0" {
		return nil, nil
	}
	return &out, nil
}

func (n *NetEase) search(ctx context.Context, q string) ([]neItem, error) {
	r, err := n.post(ctx, "search", url.Values{"platform": {"wyy"}, "keyword": {q}, "page": {"1"}, "size": {"20"}})
	if r == nil {
		return nil, err
	}
	return r.Data.List, nil
}

func queries(t meta.Track) []string {
	var out []string
	add := func(q string) {
		q = strings.TrimSpace(q)
		for _, o := range out {
			if o == q {
				return
			}
		}
		if q != "" && len(out) < 3 {
			out = append(out, q)
		}
	}
	add(t.Title + " " + t.Artist)
	add(t.Title)
	if len(t.Artists) > 1 {
		add(t.Title + " " + t.Artists[0] + " " + t.Artists[1])
	}
	return out
}

func (n *NetEase) Search(ctx context.Context, t meta.Track, f format.Format) ([]Result, error) {
	want := "flac"
	if f == format.MP3 {
		want = "mp3"
	}
	for _, q := range queries(t) {
		items, err := n.search(ctx, q)
		if err != nil {
			return nil, err
		}
		var out []Result
		for _, it := range items {
			id := str(it.ID)
			if id == "" || it.Name == "" {
				continue
			}
			kbps, have := 0, false
			for _, m := range it.Minfo {
				if m.Format == want {
					have = true
					kbps, _ = strconv.Atoi(str(m.Bitrate))
				}
			}
			dur, _ := strconv.Atoi(str(it.Duration))
			if !have || (t.DurationMs > 0 && dur > 0 && abs(dur*1000-t.DurationMs) > neDurationTolMs) {
				continue // fan clips and live cuts share titles; another length is another recording
			}
			r := Result{Source: "netease", ID: id, Extra: map[string]string{
				"format": want, "bitrate": strconv.Itoa(kbps), "time": str(it.Time), "sign": str(it.Sign), "query": q}}
			r.Title, r.DurationMs = it.Name, dur*1000
			for _, a := range strings.Split(it.Artist, "/") {
				if a = strings.TrimSpace(a); a != "" {
					r.Artists = append(r.Artists, a)
				}
			}
			if want == "mp3" {
				r.Kbps = kbps
			}
			out = append(out, r)
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, nil
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// mediaURL asks getUrl with the item's sign; an expired sign gets one re-search to refresh it.
func (n *NetEase) mediaURL(ctx context.Context, r Result) (string, error) {
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := n.post(ctx, "getUrl", url.Values{"platform": {"wyy"}, "songid": {r.ID}, "format": {r.Extra["format"]},
			"bitrate": {r.Extra["bitrate"]}, "time": {r.Extra["time"]}, "sign": {r.Extra["sign"]}})
		if err != nil {
			return "", err
		}
		if resp != nil && resp.Data.URL != "" {
			return strings.Replace(resp.Data.URL, "http://", "https://", 1), nil // media is fetched over https only
		}
		if attempt == 0 {
			items, err := n.search(ctx, r.Extra["query"])
			if err != nil {
				return "", err
			}
			for _, it := range items {
				if str(it.ID) == r.ID {
					r.Extra["time"], r.Extra["sign"] = str(it.Time), str(it.Sign)
				}
			}
		}
	}
	return "", fmt.Errorf("netease: no media url for %s", r.ID)
}

func (n *NetEase) Open(ctx context.Context, r Result, from int64) (*freelane.Stream, error) {
	u, err := n.mediaURL(ctx, r)
	if err != nil {
		return nil, err
	}
	return getRange(ctx, n.HTTP, u, from)
}
