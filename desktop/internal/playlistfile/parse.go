// Package playlistfile reads playlist files (CSV, M3U/M3U8, JSPF/JSON, XSPF)
// into rows and turns them into a meta.Release. Parsing does no matching;
// ToRelease reuses enrich for the ISRC lookups.
package playlistfile

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/enrich"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	MaxRows     = 5000
	maxBytes    = 16 << 20
	maxField    = 500
	maxDuration = 86_400_000
	maxSkipped  = 100
)

type Row struct {
	Title, Artist, Album, ISRC, SpotifyID string
	DurationMs                            int
}

type Skipped struct {
	Line   int
	Reason string
}

var (
	isrcRe      = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}[0-9]{7}$`)
	spotifyRe   = regexp.MustCompile(`[A-Za-z0-9]{22}$`)
	artistSep   = regexp.MustCompile(`\s*;\s*|\s+/\s+`)
	extinfRe    = regexp.MustCompile(`(?i)^#EXTINF:\s*(-?\d+)[^,]*,\s*(.*)$`)
	hmsRe       = regexp.MustCompile(`^(\d+):(\d{1,2})(?::(\d{1,2}))?$`)
	underscores = strings.NewReplacer("_", " ")
)

// collector applies the row cap and the bad-row bookkeeping for every format.
type collector struct {
	rows    []Row
	skipped []Skipped
	more    int    // skipped rows past maxSkipped
	title   string // the playlist's own name, when the format carries one
}

func (c *collector) skip(line int, reason string) {
	if len(c.skipped) >= maxSkipped {
		c.more++
		return
	}
	c.skipped = append(c.skipped, Skipped{line, reason})
}

// add validates one row; false means the cap is reached and parsing should stop.
func (c *collector) add(line int, r Row) bool {
	r.Title, r.Artist, r.Album = clean(r.Title), clean(r.Artist), clean(r.Album)
	if r.Title == "" {
		c.skip(line, "no title")
		return true
	}
	if r.Artist == "" {
		c.skip(line, "no artist")
		return true
	}
	if len(c.rows) >= MaxRows {
		c.skipped = append(c.skipped, Skipped{line, fmt.Sprintf("more than %d rows; the rest were ignored", MaxRows)}) // never dropped by the skip cap
		return false
	}
	r.ISRC = normISRC(r.ISRC)
	if r.DurationMs < 1 || r.DurationMs > maxDuration {
		r.DurationMs = 0
	}
	c.rows = append(c.rows, r)
	return true
}

func clean(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if len(s) > maxField {
		s = strings.ToValidUTF8(s[:maxField], "")
	}
	return strings.TrimSpace(s)
}

func normISRC(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s))
	if isrcRe.MatchString(s) {
		return s
	}
	return ""
}

// isrcFromIdentifier reads "isrc:CC..." / ".../isrc/CC..." style identifiers.
func isrcFromIdentifier(s string) string {
	l := strings.ToLower(s)
	for _, p := range []string{"isrc:", "isrc/"} {
		if i := strings.LastIndex(l, p); i >= 0 {
			return normISRC(s[i+len(p):])
		}
	}
	return normISRC(s)
}

func parseDuration(s string, headerMs bool) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		if headerMs || n > 10000 { // a bare number that large can only be ms already
			return n
		}
		return n * 1000
	}
	if m := hmsRe.FindStringSubmatch(s); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		secs := a*60 + b
		if m[3] != "" {
			c, _ := strconv.Atoi(m[3])
			secs = a*3600 + b*60 + c
		}
		return secs * 1000
	}
	return 0
}

// Parse reads a playlist file. The format comes from the file name.
func Parse(name string, data []byte) ([]Row, []Skipped, error) {
	rows, skipped, _, err := ParseTitled(name, data)
	return rows, skipped, err
}

// ParseTitled is Parse plus the playlist's own name (M3U8 #PLAYLIST, JSPF/XSPF title), "" when it has none.
func ParseTitled(name string, data []byte) ([]Row, []Skipped, string, error) {
	if len(data) > maxBytes {
		return nil, nil, "", errors.New("playlist file is too large")
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	c := &collector{}
	var err error
	switch ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")); ext {
	case "csv", "tsv":
		err = parseCSV(data, c)
	case "m3u", "m3u8":
		parseM3U(string(data), c)
	case "jspf", "json":
		err = parseJSPF(data, c)
	case "xspf", "xml":
		err = parseXSPF(data, c)
	case "txt":
		err = errors.New("plain-text lists cannot be re-imported reliably; export as CSV, M3U8, XSPF or JSON instead")
	default:
		err = fmt.Errorf("unsupported playlist file type %q; use CSV, M3U8, XSPF or JSON", ext)
	}
	if err != nil {
		return nil, nil, "", err
	}
	if c.more > 0 {
		c.skipped = append(c.skipped, Skipped{0, fmt.Sprintf("and %d more skipped rows", c.more)})
	}
	return c.rows, c.skipped, clean(c.title), nil
}

// ---- CSV

var headerAliases = map[string][]string{
	"title":    {"track name", "title", "song", "name", "track", "track title", "song name", "titre"},
	"artist":   {"artist name(s)", "artist name", "artist", "artists", "creator", "artist names", "artiste"},
	"album":    {"album", "album name", "album title"},
	"isrc":     {"isrc", "isrc code"},
	"duration": {"track duration (ms)", "duration (ms)", "duration ms", "duration", "length", "time", "track duration"},
	"spotify":  {"track uri", "spotify uri", "spotify id", "spotify track id"},
	"type":     {"type", "category", "kind"},
}

func normHeader(h string) string {
	return strings.Join(strings.Fields(strings.ToLower(underscores.Replace(strings.TrimPrefix(h, "\ufeff")))), " ")
}

func detectDelim(data []byte) rune {
	line := data
	if i := bytes.IndexAny(line, "\r\n"); i >= 0 {
		line = line[:i]
	}
	best, bestN := ',', -1
	for _, d := range []rune{',', ';', '\t', '|'} {
		n, q := 0, false
		for _, ch := range string(line) {
			if ch == '"' {
				q = !q
			} else if !q && ch == d {
				n++
			}
		}
		if n > bestN {
			best, bestN = d, n
		}
	}
	return best
}

func parseCSV(data []byte, c *collector) error {
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = detectDelim(data)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("not a readable CSV file: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		n := normHeader(h)
		for k, names := range headerAliases {
			if _, set := col[k]; set {
				continue
			}
			for _, a := range names {
				if a == n { // first header wins: track artist comes before album artist
					col[k] = i
				}
			}
		}
	}
	if _, ok := col["title"]; !ok {
		return fmt.Errorf("no recognisable track/title column; found: %s", strings.Join(head[:min(len(head), 8)], ", "))
	}
	durMs := false
	if di, ok := col["duration"]; ok {
		h := normHeader(head[di])
		durMs = strings.Contains(h, "(ms)") || strings.Contains(h, " ms")
	}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				c.skip(pe.Line, "unreadable row")
				continue
			}
			return err
		}
		line, _ := r.FieldPos(0)
		get := func(k string) string {
			if i, ok := col[k]; ok && i < len(rec) {
				return rec[i]
			}
			return ""
		}
		if t := strings.ToLower(clean(get("type"))); t != "" && t != "track" && t != "song" {
			c.skip(line, "not a track row (type="+t+")")
			continue
		}
		row := Row{Title: get("title"), Artist: get("artist"), Album: get("album"), ISRC: get("isrc"),
			DurationMs: parseDuration(get("duration"), durMs)}
		if m := spotifyRe.FindString(strings.TrimSpace(get("spotify"))); m != "" {
			row.SpotifyID = m
		}
		if !c.add(line, row) {
			return nil
		}
	}
}

// ---- M3U

func parseM3U(text string, c *collector) {
	var pending *Row
	for i, ln := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		ln = strings.TrimSpace(ln)
		switch {
		case ln == "":
		case ln[0] == '#':
			if t, ok := strings.CutPrefix(ln, "#PLAYLIST:"); ok {
				c.title = t
			} else if m := extinfRe.FindStringSubmatch(ln); m != nil {
				secs, _ := strconv.Atoi(m[1])
				row := Row{Title: m[2]}
				// "Artist - Title" is the EXTINF convention; split on the first " - " only.
				if k := strings.Index(m[2], " - "); k > 0 {
					row.Artist, row.Title = m[2][:k], m[2][k+3:]
				}
				if secs > 0 {
					row.DurationMs = secs * 1000
				}
				pending = &row
			}
		default: // a media line
			p := pending
			pending = nil
			if p == nil || clean(p.Title) == "" {
				c.skip(i+1, "no #EXTINF metadata for this entry")
			} else if clean(p.Artist) == "" {
				c.skip(i+1, "no artist in #EXTINF")
			} else if !c.add(i+1, *p) {
				return
			}
		}
	}
}

// ---- JSPF / our own JSON export

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func parseJSPF(data []byte, c *collector) error {
	var top map[string]any
	if err := json.Unmarshal(data, &top); err != nil {
		return fmt.Errorf("not valid JSON: %w", err)
	}
	pl := top
	if o, ok := top["playlist"].(map[string]any); ok { // JSPF nests an object; our export uses a title string
		pl = o
	}
	c.title = str(top["playlist"])
	if c.title == "" {
		c.title = str(pl["title"])
	}
	list, _ := pl["track"].([]any)
	if list == nil {
		list, _ = pl["tracks"].([]any)
	}
	for i, it := range list {
		t, _ := it.(map[string]any)
		artist := str(t["creator"])
		if artist == "" {
			artist = str(t["artist"])
		}
		if as, ok := t["artists"].([]any); ok {
			var names []string
			for _, a := range as {
				if s := clean(str(a)); s != "" {
					names = append(names, s)
				}
			}
			artist = strings.Join(names, "; ") // an explicit array is kept as given
		}
		row := Row{Title: str(t["title"]), Artist: artist, Album: str(t["album"]), ISRC: str(t["isrc"])}
		if n, ok := t["duration_ms"].(float64); ok {
			row.DurationMs = int(n)
		} else if n, ok := t["duration"].(float64); ok {
			row.DurationMs = int(n) // JSPF durations are milliseconds
		}
		if normISRC(row.ISRC) == "" {
			ids, _ := t["identifier"].([]any)
			if s := str(t["identifier"]); s != "" {
				ids = append(ids, s)
			}
			for _, id := range ids {
				if row.ISRC = isrcFromIdentifier(str(id)); row.ISRC != "" {
					break
				}
			}
		}
		if !c.add(i+1, row) {
			return nil
		}
	}
	return nil
}

// ---- XSPF

func parseXSPF(data []byte, c *collector) error {
	var doc struct {
		Title  string `xml:"title"`
		Tracks []struct {
			Title      string `xml:"title"`
			Creator    string `xml:"creator"`
			Album      string `xml:"album"`
			Identifier string `xml:"identifier"`
			Duration   string `xml:"duration"`
		} `xml:"trackList>track"`
	}
	d := xml.NewDecoder(bytes.NewReader(data)) // stdlib default: no custom entity expansion
	if err := d.Decode(&doc); err != nil {
		return fmt.Errorf("malformed XSPF/XML: %w", err)
	}
	c.title = doc.Title
	for i, t := range doc.Tracks {
		ms, _ := strconv.Atoi(strings.TrimSpace(t.Duration))
		row := Row{Title: t.Title, Artist: t.Creator, Album: t.Album, ISRC: isrcFromIdentifier(t.Identifier), DurationMs: ms}
		if !c.add(i+1, row) {
			return nil
		}
	}
	return nil
}

// ---- Release

// ToRelease builds a playlist release (Title = file name without extension).
// Rows with an ISRC are read from Deezer by it, rows without go through
// enrich's strict guess, and the rest stay text-only for the direct sources.
// d must not be nil. Lookups are bounded by enrich (pool of 8, shared rate limit, 5,000 calls) and ctx.
// progress (may be nil) gets enrich's (done, total).
func ToRelease(ctx context.Context, d *meta.Deezer, name string, rows []Row, progress func(done, total int)) meta.Release {
	r := meta.Release{Kind: links.Playlist, Title: strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))}
	if len(rows) > MaxRows {
		rows, r.Truncated, r.Note = rows[:MaxRows], true, fmt.Sprintf("only the first %d rows were used", MaxRows)
	}
	for _, row := range rows {
		var artists []string
		for _, a := range artistSep.Split(row.Artist, -1) {
			if a = strings.TrimSpace(a); a != "" {
				artists = append(artists, a)
			}
		}
		r.Tracks = append(r.Tracks, meta.Track{Title: row.Title, Artist: strings.Join(artists, ", "), Artists: artists,
			Album: row.Album, ISRC: row.ISRC, DurationMs: row.DurationMs, Source: "file"})
	}
	enrich.Enrich(ctx, d, &r, nil, progress)
	return r
}
