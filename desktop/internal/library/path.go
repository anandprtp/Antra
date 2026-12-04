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

var reserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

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
	base := strings.ToUpper(strings.SplitN(s, ".", 2)[0])
	base = strings.TrimRight(base, " ")
	if reserved[base] || (len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9') {
		s += "_"
	}
	return s
}

// RelPath is Artist/<year - >Album/NN - Title.flac relative to the library root.
func RelPath(t meta.Track) string {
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
		title = fmt.Sprintf("%02d - %s", t.TrackNumber, title)
	}
	return filepath.Join(Sanitize(artist), Sanitize(album), Sanitize(title)+".flac")
}
