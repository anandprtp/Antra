// Package tag writes and reads FLAC, MP3 (ID3v2.3) and MP4/M4A tags,
// ReplayGain tags and embedded covers. The field map per container follows
// the Python tagger (antra/utils/tagger.py). Every write goes to a temp file in
// the same directory and is renamed over the original; the original is never
// edited in place.
package tag

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrUnsupported is returned for a container this package does not tag.
var ErrUnsupported = errors.New("tag: unsupported file type")

// Fields are the values to write. Title and artists arrive already transformed.
type Fields struct {
	Title                 string
	Artists, AlbumArtists []string
	Album, Date, Year     string
	Track, TrackTotal     int
	Disc                  int
	Genres                []string
	Label, Composer       string
	ISRC, UPC, ISWC       string
	SpotifyID             string
	AudioTraits           []string
	Explicit              *bool // nil = unknown: no advisory is written
	Lyrics, SyncedLyrics  string
	Cover                 *Cover
	Provenance            map[string]string // ANTRA_VERSION, ANTRA_DOWNLOADED, ANTRA_SOURCE
	Separator             string            // "" = multi-value where the container allows it
}

// Cover is an image ready to embed.
type Cover struct {
	Data        []byte
	MIME        string
	W, H, Depth int
}

// Options are the user's tag settings.
type Options struct {
	Disabled   map[string]bool // ids from Toggles
	DateFormat string          // iso (default), year, dmy, mdy
	ID3v1      bool
}

// Gain is one ReplayGain value pair.
type Gain struct{ DB, Peak float64 }

// Toggles are the tag ids a user may switch off (Python TAG_FIELDS).
var Toggles = []string{"title", "artist", "album", "album_artist", "cover", "track_number", "track_total", "disc_number", "date", "year", "genre", "label", "composer", "isrc", "barcode", "iswc", "spotify_id", "audio_traits", "advisory", "lyrics", "synced_lyrics"}

func (o Options) want(id string) bool { return !o.Disabled[id] }

// Write tags the file at path. Empty or disabled fields leave the existing tag alone.
func Write(path string, f Fields, o Options) error {
	switch ext(path) {
	case ".flac":
		return writeFLAC(path, f, o)
	case ".mp3":
		return writeMP3(path, f, o)
	case ".m4a", ".mp4":
		return writeMP4(path, f, o)
	}
	return ErrUnsupported
}

// Read returns the tags this package knows how to map back.
func Read(path string) (Fields, error) {
	switch ext(path) {
	case ".flac":
		return readFLAC(path)
	case ".mp3":
		return readMP3(path)
	case ".m4a", ".mp4":
		return readMP4(path)
	}
	return Fields{}, ErrUnsupported
}

// ReplayGain tag names (Python replaygain.py); MP4 uses them lower-case.
const (
	rgTrackGain = "REPLAYGAIN_TRACK_GAIN"
	rgTrackPeak = "REPLAYGAIN_TRACK_PEAK"
	rgAlbumGain = "REPLAYGAIN_ALBUM_GAIN"
	rgAlbumPeak = "REPLAYGAIN_ALBUM_PEAK"
)

// WriteReplayGain writes track (and album) gain. A nil album clears stale
// album tags. Existing tags in any letter case are replaced, not duplicated.
func WriteReplayGain(path string, track, album *Gain) error {
	vals := map[string]string{}
	if track != nil {
		vals[rgTrackGain] = fmt.Sprintf("%+.2f dB", track.DB)
		vals[rgTrackPeak] = fmt.Sprintf("%.6f", track.Peak)
	}
	if album != nil {
		vals[rgAlbumGain] = fmt.Sprintf("%+.2f dB", album.DB)
		vals[rgAlbumPeak] = fmt.Sprintf("%.6f", album.Peak)
	}
	remove := map[string]bool{rgAlbumGain: true, rgAlbumPeak: true}
	for k := range vals {
		remove[k] = true
	}
	switch ext(path) {
	case ".flac":
		return rgFLAC(path, vals, remove)
	case ".mp3":
		return rgMP3(path, vals, remove)
	case ".m4a", ".mp4":
		return rgMP4(path, vals, remove)
	}
	return ErrUnsupported
}

func ext(p string) string { return strings.ToLower(filepath.Ext(p)) }

func sortedKeys(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }

// artistValues: the list as-is, or one joined string when a separator is chosen.
func artistValues(a []string, sep string) []string {
	a = nonEmpty(a)
	if len(a) == 0 || sep == "" {
		return a
	}
	return []string{strings.Join(a, sep)}
}

func joined(a []string, sep string) string {
	if sep == "" {
		sep = ", "
	}
	return strings.Join(nonEmpty(a), sep)
}

func nonEmpty(a []string) []string {
	var out []string
	for _, s := range a {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

var fullDate = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})`)

// dateText renders the date tag (Python render_date). isoOnly is for ID3,
// whose date frames are structured, so dmy/mdy stay ISO there.
func dateText(f Fields, format string, isoOnly bool) string {
	t := strings.TrimSpace(f.Date)
	if t == "" {
		t = strings.TrimSpace(f.Year)
	}
	if t == "" {
		return ""
	}
	if isoOnly && (format == "dmy" || format == "mdy") {
		format = "iso"
	}
	if format == "year" {
		if len(t) >= 4 && isDigits(t[:4]) {
			return t[:4]
		}
		return t
	}
	m := fullDate.FindStringSubmatch(t)
	if m == nil || (format != "dmy" && format != "mdy") {
		return t
	}
	if format == "dmy" {
		return m[3] + "/" + m[2] + "/" + m[1]
	}
	return m[2] + "/" + m[3] + "/" + m[1]
}

// yearText is the bare 4-digit year, independent of the date format.
func yearText(f Fields) string {
	t := strings.TrimSpace(f.Date)
	if t == "" {
		t = strings.TrimSpace(f.Year)
	}
	if len(t) >= 4 && isDigits(t[:4]) {
		return t[:4]
	}
	return ""
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// trackText is "n" or "n/total".
func trackText(f Fields, o Options) string {
	s := strconv.Itoa(f.Track)
	if f.TrackTotal > 0 && o.want("track_total") {
		s += "/" + strconv.Itoa(f.TrackTotal)
	}
	return s
}

func parseNum(s string) (n, total int) {
	a, b, _ := strings.Cut(strings.TrimSpace(s), "/")
	n, _ = strconv.Atoi(strings.TrimSpace(a))
	total, _ = strconv.Atoi(strings.TrimSpace(b))
	return
}

// lyricLines keeps the lyric toggles' Python behaviour: plain backfills from LRC.
func lyricTexts(f Fields, o Options) (plain, synced string) {
	if o.want("synced_lyrics") {
		synced = f.SyncedLyrics
	}
	if o.want("lyrics") {
		plain = f.Lyrics
		if plain == "" {
			plain = synced
		}
	}
	return
}

var (
	lrcLead  = regexp.MustCompile(`^((?:\[\d{1,3}:\d{2}(?:[.:]\d{1,3})?\])+)(.*)$`)
	lrcStamp = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)
)

type syltLine struct {
	text string
	ms   uint32
}

// lrcToSYLT turns LRC into time-ordered (text, ms) pairs (Python lrc_to_sylt_frames).
func lrcToSYLT(lrc string) []syltLine {
	var out []syltLine
	for _, line := range strings.Split(lrc, "\n") {
		m := lrcLead.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		text := strings.TrimSpace(m[2])
		for _, s := range lrcStamp.FindAllStringSubmatch(m[1], -1) {
			mi, _ := strconv.Atoi(s[1])
			se, _ := strconv.Atoi(s[2])
			ms := (mi*60 + se) * 1000
			if s[3] != "" {
				fr := (s[3] + "00")[:3]
				v, _ := strconv.Atoi(fr)
				ms += v
			}
			out = append(out, syltLine{text, uint32(ms)})
		}
	}
	slices.SortStableFunc(out, func(a, b syltLine) int { return int(a.ms) - int(b.ms) })
	return out
}

// afterTempWrite is a test hook run after the temp file is complete, before rename.
var afterTempWrite func(tmp string) error

// replaceFile writes the new file through a temp file in the same directory
// and renames it over path. On any error the temp file is removed and path is
// untouched. write must close any handle it opens on path before returning.
func replaceFile(path string, write func(w io.Writer) error) (err error) {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".antra-tag-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if err = write(tmp); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(name, st.Mode().Perm())
	if afterTempWrite != nil {
		if err = afterTempWrite(name); err != nil {
			return err
		}
	}
	return os.Rename(name, path)
}
