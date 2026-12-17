package podcast

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type nsText struct {
	XMLName xml.Name
	V       string `xml:",chardata"`
}

func plainTitle(ts []nsText) string {
	for _, t := range ts {
		if t.XMLName.Space == "" {
			return strings.TrimSpace(t.V)
		}
	}
	if len(ts) > 0 {
		return strings.TrimSpace(ts[0].V)
	}
	return ""
}

type rssItem struct {
	Titles    []nsText `xml:"title"` // <title> and <itunes:title> both land here; the plain one wins
	GUID      string   `xml:"guid"`
	PubDate   string   `xml:"pubDate"`
	Enclosure struct {
		URL string `xml:"url,attr"`
	} `xml:"enclosure"`
	Duration string `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd duration"`
	Image    struct {
		Href string `xml:"href,attr"`
	} `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd image"`
}

// feed fetches and parses an RSS feed (16 MiB cap), newest first. Items without audio are dropped.
func (d Deps) feed(ctx context.Context, raw string) ([]episode, error) {
	if raw == "" {
		return nil, errors.New("this show has no public feed")
	}
	u := upgrade(raw)
	if err := d.check(u); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := d.media().Do(req)
	if err != nil {
		return nil, fmt.Errorf("feed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("feed: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRSS))
	if err != nil {
		return nil, fmt.Errorf("feed: %w", err)
	}
	return parseFeed(body)
}

func parseFeed(body []byte) ([]episode, error) {
	var v struct {
		Items []rssItem `xml:"channel>item"`
	}
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(cs string, in io.Reader) (io.Reader, error) {
		b, err := io.ReadAll(in)
		if err != nil || utf8.Valid(b) {
			return bytes.NewReader(b), err
		}
		// shortcut: any non-UTF-8 feed is read as Latin-1/Windows-1252; add real charsets if one shows up.
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		return strings.NewReader(string(r)), nil
	}
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("feed: %w", err)
	}
	var eps []episode
	for _, it := range v.Items {
		if it.Enclosure.URL == "" {
			continue
		}
		eps = append(eps, episode{title: plainTitle(it.Titles), guid: strings.TrimSpace(it.GUID), date: rssDate(it.PubDate),
			audio: upgrade(strings.TrimSpace(it.Enclosure.URL)), art: upgrade(it.Image.Href), durMs: duration(it.Duration)})
	}
	sort.SliceStable(eps, func(i, j int) bool { return eps[i].date > eps[j].date })
	return eps, nil
}

var rssLayouts = []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700", "Mon, 02 Jan 2006 15:04 -0700", time.RFC3339}

// rssDate is the pubDate as YYYY-MM-DD in UTC, "" when unreadable.
func rssDate(s string) string {
	s = strings.TrimSpace(s)
	for _, l := range rssLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC().Format("2006-01-02")
		}
	}
	return ""
}

// duration reads itunes:duration (seconds, MM:SS or HH:MM:SS) in ms; 0 when unknown.
func duration(s string) int {
	sec := 0
	for _, p := range strings.Split(strings.TrimSpace(s), ":") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return 0
		}
		sec = sec*60 + n
	}
	return sec * 1000
}
