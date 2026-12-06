// Package export writes a job's tracklist as CSV, Text, M3U8, XSPF or JSON
// (behaviour of antra/utils/playlist_export.py).
package export

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Row is one track and the file it was saved to ("" when it was not saved).
type Row struct {
	Track meta.Track
	Path  string
}

// Formats are the accepted format names; Ext maps each to its file extension.
var Ext = map[string]string{"csv": ".csv", "txt": ".txt", "m3u8": ".m3u8", "xspf": ".xspf", "json": ".json"}

// Write renders rows in format into out. title is the release name.
func Write(out, format string, rows []Row, title string) error {
	format = strings.ToLower(strings.TrimSpace(format))
	if _, ok := Ext[format]; !ok {
		return fmt.Errorf("unsupported export format %q", format)
	}
	if len(rows) == 0 {
		return fmt.Errorf("nothing to export")
	}
	var b []byte
	var err error
	switch format {
	case "csv":
		b, err = renderCSV(rows)
	case "m3u8":
		b = renderM3U8(rows, title, out)
	case "xspf":
		b = renderXSPF(rows, title, out)
	case "json":
		b, err = renderJSON(rows, title)
	default:
		b = renderTXT(rows, title)
	}
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(out, b)
}

func artists(t meta.Track) string {
	if len(t.Artists) > 0 {
		return strings.Join(t.Artists, ", ")
	}
	return t.Artist
}

func uri(t meta.Track) string {
	switch {
	case t.SpotifyID != "":
		return "spotify:track:" + t.SpotifyID
	case t.DeezerID != "":
		return "https://www.deezer.com/track/" + t.DeezerID
	}
	return ""
}

func itoa(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

type column struct {
	header string
	cell   func(meta.Track) string
}

// Exportify's header names and order (the website's importer reads them).
var columns = []column{
	{"Track URI", uri},
	{"Track Name", func(t meta.Track) string { return t.Title }},
	{"Album Name", func(t meta.Track) string { return t.Album }},
	{"Artist Name(s)", artists},
	{"Album Artist Name(s)", func(t meta.Track) string { return t.AlbumArtist }},
	{"Release Date", func(t meta.Track) string { return t.ReleaseDate }},
	{"Duration (ms)", func(t meta.Track) string { return itoa(t.DurationMs) }},
	{"Explicit", func(t meta.Track) string {
		if t.Explicit == nil {
			return "" // unknown is not clean
		}
		return strconv.FormatBool(*t.Explicit)
	}},
	{"ISRC", func(t meta.Track) string { return t.ISRC }},
	{"Track Number", func(t meta.Track) string { return itoa(t.TrackNumber) }},
	{"Disc Number", func(t meta.Track) string { return itoa(t.DiscNumber) }},
	{"Genres", func(t meta.Track) string { return strings.Join(t.Genres, ", ") }},
	{"Record Label", func(t meta.Track) string { return t.Label }},
	{"UPC", func(t meta.Track) string { return t.UPC }},
}

// renderCSV leaves out a column that is empty for every track, and starts with a BOM so Excel
// reads accents.
func renderCSV(rows []Row) ([]byte, error) {
	var used []column
	for _, c := range columns {
		for _, r := range rows {
			if c.cell(r.Track) != "" {
				used = append(used, c)
				break
			}
		}
	}
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	head := make([]string, len(used))
	for i, c := range used {
		head[i] = c.header
	}
	if err := w.Write(head); err != nil {
		return nil, err
	}
	for _, r := range rows {
		rec := make([]string, len(used))
		for i, c := range used {
			rec[i] = c.cell(r.Track)
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// location is the saved file's path as written in a playlist: relative to the export file when
// it lies inside that folder, else absolute. "" when the file is missing.
func location(path, out string) string {
	if path == "" {
		return ""
	}
	if _, err := os.Stat(fsutil.Long(path)); err != nil {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	if dir, err := filepath.Abs(filepath.Dir(out)); err == nil {
		if rel, err := filepath.Rel(dir, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(abs)
}

func renderM3U8(rows []Row, title, out string) []byte {
	lines := []string{"#EXTM3U"}
	if title != "" {
		lines = append(lines, "#PLAYLIST:"+title)
	}
	for _, r := range rows {
		loc := location(r.Path, out)
		if loc == "" {
			continue
		}
		secs := -1
		if r.Track.DurationMs > 0 {
			secs = r.Track.DurationMs / 1000
		}
		a := artists(r.Track)
		if a == "" {
			a = "Unknown Artist"
		}
		lines = append(lines, fmt.Sprintf("#EXTINF:%d,%s - %s", secs, a, r.Track.Title), loc)
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// xmlEsc escapes & < > like Python's xml.sax.saxutils.escape.
var xmlEsc = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func renderXSPF(rows []Row, title, out string) []byte {
	o := []string{`<?xml version="1.0" encoding="UTF-8"?>`, `<playlist version="1" xmlns="http://xspf.org/ns/0/">`}
	if title != "" {
		o = append(o, "  <title>"+xmlEsc.Replace(title)+"</title>")
	}
	o = append(o, "  <creator>Antra</creator>", "  <trackList>")
	for _, r := range rows {
		loc := location(r.Path, out)
		if loc == "" {
			continue
		}
		t := r.Track
		o = append(o, "    <track>", "      <location>"+xmlEsc.Replace(loc)+"</location>",
			"      <title>"+xmlEsc.Replace(t.Title)+"</title>")
		if a := artists(t); a != "" {
			o = append(o, "      <creator>"+xmlEsc.Replace(a)+"</creator>")
		}
		if t.Album != "" {
			o = append(o, "      <album>"+xmlEsc.Replace(t.Album)+"</album>")
		}
		if t.TrackNumber > 0 {
			o = append(o, fmt.Sprintf("      <trackNum>%d</trackNum>", t.TrackNumber))
		}
		if t.DurationMs > 0 {
			o = append(o, fmt.Sprintf("      <duration>%d</duration>", t.DurationMs))
		}
		if t.ISRC != "" {
			o = append(o, "      <identifier>isrc:"+xmlEsc.Replace(t.ISRC)+"</identifier>")
		}
		if t.ArtURL != "" {
			o = append(o, "      <image>"+xmlEsc.Replace(t.ArtURL)+"</image>")
		}
		if u := uri(t); u != "" {
			o = append(o, "      <info>"+xmlEsc.Replace(u)+"</info>")
		}
		o = append(o, "    </track>")
	}
	o = append(o, "  </trackList>", "</playlist>")
	return []byte(strings.Join(o, "\n") + "\n")
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nilIfZero(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

func renderJSON(rows []Row, title string) ([]byte, error) {
	type jt struct {
		TrackURI     string   `json:"track_uri"`
		Title        string   `json:"title"`
		Artists      []string `json:"artists"`
		Album        string   `json:"album"`
		AlbumArtists []string `json:"album_artists"`
		ReleaseDate  *string  `json:"release_date"`
		ReleaseYear  *int     `json:"release_year"`
		DurationMs   *int     `json:"duration_ms"`
		ISRC         *string  `json:"isrc"`
		UPC          *string  `json:"upc"`
		TrackNumber  *int     `json:"track_number"`
		DiscNumber   *int     `json:"disc_number"`
		Genres       []string `json:"genres"`
		Label        *string  `json:"label"`
		Composer     *string  `json:"composer"`
		Explicit     *bool    `json:"explicit"`
		ArtworkURL   *string  `json:"artwork_url"`
		Source       *string  `json:"source_service"`
	}
	list := make([]jt, 0, len(rows))
	for _, r := range rows {
		t := r.Track
		as := t.Artists
		if len(as) == 0 && t.Artist != "" {
			as = []string{t.Artist}
		}
		var aa []string
		if t.AlbumArtist != "" {
			aa = []string{t.AlbumArtist}
		}
		list = append(list, jt{uri(t), t.Title, nz(as), t.Album, nz(aa), nilIfEmpty(t.ReleaseDate), nilIfZero(t.Year),
			nilIfZero(t.DurationMs), nilIfEmpty(t.ISRC), nilIfEmpty(t.UPC), nilIfZero(t.TrackNumber), nilIfZero(t.DiscNumber),
			nz(t.Genres), nilIfEmpty(t.Label), nilIfEmpty(t.Composer), t.Explicit, nilIfEmpty(t.ArtURL), nilIfEmpty(t.Source)})
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(map[string]any{"generator": "Antra", "playlist": title, "source_url": "", "track_count": len(rows), "tracks": list})
	return buf.Bytes(), err
}

func nz(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func renderTXT(rows []Row, title string) []byte {
	var lines []string
	if title != "" {
		lines = append(lines, title, strings.Repeat("=", len([]rune(title))), "")
	}
	width := len(strconv.Itoa(len(rows)))
	for i, r := range rows {
		t := r.Track
		a := artists(t)
		if a == "" {
			a = "Unknown Artist"
		}
		row := fmt.Sprintf("%*d. %s - %s", width, i+1, a, t.Title)
		if t.Album != "" {
			row += "  [" + t.Album + "]"
		}
		if t.DurationMs > 0 {
			s := t.DurationMs / 1000
			row += fmt.Sprintf("  (%d:%02d)", s/60, s%60)
		}
		lines = append(lines, row)
	}
	n := "tracks"
	if len(rows) == 1 {
		n = "track"
	}
	lines = append(lines, "", fmt.Sprintf("%d %s", len(rows), n))
	return []byte(strings.Join(lines, "\n") + "\n")
}
