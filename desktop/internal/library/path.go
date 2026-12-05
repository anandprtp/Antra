// Package library decides where tracks live, writes their FLAC tags and places them atomically.
package library

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const maxPart = 120

var reserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true}

func isReserved(base string) bool {
	if reserved[base] {
		return true
	}
	r := []rune(base)
	if len(r) == 4 && (string(r[:3]) == "COM" || string(r[:3]) == "LPT") {
		return (r[3] >= '1' && r[3] <= '9') || r[3] == '\u00b9' || r[3] == '\u00b2' || r[3] == '\u00b3'
	}
	return false
}

// Sanitize makes one path component safe on every OS.
func Sanitize(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	for strings.Contains(s, "..") { // never a parent reference, even glued to separators
		s = strings.ReplaceAll(s, "..", "_")
	}
	if len(s) > maxPart {
		n := maxPart
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	s = strings.TrimRight(s, ". ")
	if s == "" {
		return "_"
	}
	base, rest, _ := strings.Cut(s, ".")
	if isReserved(strings.ToUpper(strings.TrimRight(base, " "))) {
		if rest != "" || strings.Contains(s, ".") {
			s = base + "_." + rest
		} else {
			s += "_"
		}
	}
	return s
}

// RelPath is Artist/<year - >Album/NN - Title<ext> relative to the library root (ext has its dot).
func RelPath(t meta.Track, ext string) string {
	artist := t.AlbumArtist
	if artist == "" {
		artist = t.Artist
	}
	album := "Singles"
	if t.Album != "" {
		album = t.Album
		year := t.Year
		if year == 0 && len(t.ReleaseDate) >= 4 {
			fmt.Sscanf(t.ReleaseDate[:4], "%d", &year)
		}
		if year > 0 {
			album = fmt.Sprintf("%d - %s", year, album)
		}
	}
	title := t.Title
	if t.TrackNumber > 0 {
		if t.DiscNumber > 1 {
			title = fmt.Sprintf("%d-%02d - %s", t.DiscNumber, t.TrackNumber, title)
		} else {
			title = fmt.Sprintf("%02d - %s", t.TrackNumber, title)
		}
	}
	return filepath.Join(Sanitize(artist), Sanitize(album), Sanitize(title)+ext)
}
