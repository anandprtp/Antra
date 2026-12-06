package library

import (
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

// State file in the Python format (C5-R8): "TRACK:<identity key>" -> path,
// "FAILED:<identity key>" -> reason. Other keys are kept as they are.
const (
	stateFile    = ".antra_state.json"
	trackPrefix  = "TRACK:"
	failedPrefix = "FAILED:"
)

// audioExts are the files the identity index looks at (Python SUPPORTED_AUDIO_EXTENSIONS).
var audioExts = []string{".flac", ".mp3", ".aac", ".m4a", ".mp4", ".opus"}

func isAudio(name string) bool {
	e := strings.ToLower(filepath.Ext(name))
	for _, a := range audioExts {
		if e == a {
			return true
		}
	}
	return false
}

// pathKey compares paths the way the OS does (case-insensitive on Windows).
func pathKey(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return filepath.Clean(a)
	}
	return p
}

func exists(p string) bool {
	_, err := os.Stat(fsutil.Long(p))
	return err == nil
}

func (l *Library) loadState() {
	l.state = map[string]any{}
	path := filepath.Join(l.root, stateFile)
	b, err := os.ReadFile(fsutil.Long(path))
	if err != nil {
		return
	}
	if json.Unmarshal(b, &l.state) != nil || l.state == nil {
		// Keep the unreadable file: the next save would erase every earlier download.
		if err := os.Rename(fsutil.Long(path), fsutil.Long(path+".corrupt")); err != nil {
			l.noSave = true // could not keep it aside: never write over it this run
			log.Printf("library: state file unreadable and not renamed (%v); not saving state this run", err)
		}
		l.state = map[string]any{}
	}
}

func (l *Library) saveState() {
	if l.noSave {
		return
	}
	b, err := json.MarshalIndent(l.state, "", "  ")
	if err == nil {
		fsutil.WriteAtomic(filepath.Join(l.root, stateFile), b) // best effort: dedup also reads tags
	}
}

// ── identity keys (mirror Python _track_identity_keys / _identity_keys_from_values) ──

var (
	wsRE         = regexp.MustCompile(`[\s\p{Z}]+`)
	nonKeyRE     = regexp.MustCompile(`[^a-z0-9 ]+`)
	nonDigitRE   = regexp.MustCompile(`\D`)
	artistSplit  = regexp.MustCompile(`(?i)[,&/]+|[\s\p{Z}]+(?:feat\.?|ft\.?)[\s\p{Z}]+`)
	leadNumberRE = regexp.MustCompile(`^\d+\s*-\s*`)
)

func keyPart(s string) string {
	if s == "" {
		return ""
	}
	s = norm.NFKD.String(s)
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, s)
	s = wsRE.ReplaceAllString(strings.ToLower(s), " ")
	return strings.TrimSpace(nonKeyRE.ReplaceAllString(s, ""))
}

func artistsKey(artists []string) string {
	set := map[string]bool{}
	for _, a := range artists {
		for _, p := range artistSplit.Split(a, -1) {
			n := strings.TrimSpace(wsRE.ReplaceAllString(nonKeyRE.ReplaceAllString(strings.ToLower(p), ""), " "))
			if n != "" {
				set[n] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func appendUnique(keys []string, k string) []string {
	for _, x := range keys {
		if x == k {
			return keys
		}
	}
	return append(keys, k)
}

func artistsOf(t meta.Track) []string {
	if len(t.Artists) > 0 {
		return t.Artists
	}
	if t.Artist != "" {
		return []string{t.Artist}
	}
	return nil
}

func (l *Library) trackKeys(t meta.Track) []string {
	var keys []string
	if s := strings.TrimSpace(t.ISRC); s != "" {
		keys = append(keys, "isrc:"+strings.ToLower(s))
	}
	if s := strings.TrimSpace(t.SpotifyID); s != "" {
		keys = append(keys, "spotify:"+s)
	}
	if t.UPC != "" && t.TrackNumber > 0 {
		disc := t.DiscNumber
		if disc <= 0 {
			disc = 1
		}
		keys = append(keys, "upc:"+nonDigitRE.ReplaceAllString(t.UPC, "")+":"+strconv.Itoa(disc)+":"+strconv.Itoa(t.TrackNumber))
	}
	album := keyPart(t.Album)
	type variant struct {
		title   string
		artists []string
	}
	vs := []variant{{t.Title, artistsOf(t)}}
	// The transformed strings are what the tags hold, so they must match too.
	if p := l.o.Naming; p.RemoveAlbumVersion || p.FeaturedArtistsMode == "remove" || p.FeaturedArtistsMode == "move" {
		title, artists, _ := naming.Transform(t, p)
		vs = append(vs, variant{title, artists})
	}
	for _, v := range vs {
		title := keyPart(v.title)
		artist := ""
		if len(v.artists) > 0 {
			artist = keyPart(v.artists[0])
		}
		if title != "" && artist != "" {
			keys = appendUnique(keys, "title_artist:"+title+":"+artist)
			if album != "" && album != "unknown album" {
				keys = appendUnique(keys, "title_artist_album:"+title+":"+artist+":"+album)
			}
		}
		if c := artistsKey(v.artists); title != "" && c != "" {
			keys = appendUnique(keys, "title_artists:"+title+":"+c)
		}
	}
	return keys
}

// fileKeys reads the identity keys of a file from its tags (file name for
// containers tag.Read does not know). An error means "could not tell".
func fileKeys(path string) ([]string, error) {
	f, err := tag.Read(fsutil.Long(path))
	if err == tag.ErrUnsupported {
		stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		stem = strings.TrimSpace(leadNumberRE.ReplaceAllString(stem, ""))
		if stem == "" {
			stem = "Unknown Track"
		}
		return valueKeys(tag.Fields{Title: stem}), nil
	}
	if err != nil {
		return nil, err
	}
	return valueKeys(f), nil
}

func valueKeys(f tag.Fields) []string {
	var keys []string
	if s := strings.TrimSpace(f.ISRC); s != "" {
		keys = append(keys, "isrc:"+strings.ToLower(s))
	}
	if d := nonDigitRE.ReplaceAllString(f.UPC, ""); d != "" && f.Track > 0 {
		disc := f.Disc
		if disc <= 0 {
			disc = 1
		}
		keys = append(keys, "upc:"+d+":"+strconv.Itoa(disc)+":"+strconv.Itoa(f.Track))
	}
	if s := strings.TrimSpace(f.SpotifyID); s != "" {
		keys = append(keys, "spotify:"+s)
	}
	title, album, artist := keyPart(f.Title), keyPart(f.Album), ""
	if len(f.Artists) > 0 {
		artist = keyPart(f.Artists[0])
	}
	if title != "" && artist != "" {
		keys = appendUnique(keys, "title_artist:"+title+":"+artist)
	}
	if title != "" && artist != "" && album != "" && album != "unknown album" {
		keys = appendUnique(keys, "title_artist_album:"+title+":"+artist+":"+album)
	} else if title != "" {
		keys = appendUnique(keys, "title:"+title)
	}
	if c := artistsKey(f.Artists); title != "" && c != "" {
		keys = appendUnique(keys, "title_artists:"+title+":"+c)
	}
	return keys
}

func isrcOf(keys []string) string {
	for _, k := range keys {
		if strings.HasPrefix(k, "isrc:") {
			return strings.ToUpper(strings.TrimSpace(k[5:]))
		}
	}
	return ""
}

// legacyKey maps pre-TRACK: Python state keys to identity keys.
func legacyKey(k string) string {
	switch {
	case strings.HasPrefix(k, "playlist:"):
		if _, after, ok := strings.Cut(k, ":spotify:"); ok {
			return "spotify:" + after
		}
	case strings.HasPrefix(k, "isrc:"), strings.HasPrefix(k, "spotify:"), strings.HasPrefix(k, "title:"):
		return k
	}
	return ""
}

// buildIndex fills the identity index from the state, then from every audio
// file under the root. First path wins, as in Python.
func (l *Library) buildIndex() {
	if l.index != nil {
		return
	}
	l.index = map[string]string{}
	for k, v := range l.state {
		p, ok := v.(string)
		if !ok || strings.HasPrefix(k, failedPrefix) {
			continue
		}
		key := ""
		if strings.HasPrefix(k, trackPrefix) {
			key = k[len(trackPrefix):]
		} else {
			key = legacyKey(k)
		}
		if key == "" || !exists(p) {
			continue
		}
		if _, ok := l.index[key]; !ok {
			l.index[key] = p
		}
		if strings.HasPrefix(key, "isrc:") {
			l.rememberISRC(p, key[5:])
		}
	}
	long := fsutil.Long(l.root) // a deep folder past MAX_PATH must still be walked
	filepath.WalkDir(long, func(lp string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isAudio(lp) {
			return nil
		}
		p := l.root + strings.TrimPrefix(lp, long) // paths stay unprefixed in the index
		keys, err := fileKeys(p)
		if err != nil {
			return nil
		}
		for _, k := range keys {
			if _, ok := l.index[k]; !ok {
				l.index[k] = p
			}
		}
		l.rememberISRC(p, isrcOf(keys))
		return nil
	})
}

func (l *Library) rememberISRC(path, isrc string) {
	isrc = strings.ToUpper(strings.TrimSpace(isrc))
	if isrc == "" {
		return
	}
	if _, ok := l.pathISRC[pathKey(path)]; !ok {
		l.pathISRC[pathKey(path)] = isrc
	}
}

func (l *Library) knownISRC(path string) string {
	if v := l.pathISRC[pathKey(path)]; v != "" {
		return v
	}
	keys, err := fileKeys(path)
	if err != nil {
		return ""
	}
	v := isrcOf(keys)
	if v != "" {
		l.pathISRC[pathKey(path)] = v
	}
	return v
}

// differentRecording is the ISRC veto (BUG-DUPE-1): both sides known and different.
// Unknown on either side never vetoes (BUG-3).
func (l *Library) differentRecording(t meta.Track, path string) bool {
	ours := strings.ToUpper(strings.TrimSpace(t.ISRC))
	if ours == "" {
		return false
	}
	theirs := l.knownISRC(path)
	return theirs != "" && theirs != ours
}

// fileVerdict tells whether the file at path is this track: 1 same, -1 positively
// different, 0 could not tell (unreadable or untagged).
func (l *Library) fileVerdict(t meta.Track, path string) int {
	keys, err := fileKeys(path)
	if err != nil || len(keys) == 0 {
		return 0
	}
	if ours, theirs := strings.ToUpper(strings.TrimSpace(t.ISRC)), isrcOf(keys); ours != "" && theirs != "" && ours != theirs {
		return -1
	}
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	for _, k := range l.trackKeys(t) {
		if have[k] {
			return 1
		}
	}
	return -1
}

// markDone records a placed file in the state, the index and the ISRC memory.
func (l *Library) markDone(t meta.Track, path string) {
	path = absPath(path)
	l.rememberISRC(path, t.ISRC)
	for _, k := range l.trackKeys(t) {
		l.state[trackPrefix+k] = path
		if l.index != nil {
			l.index[k] = path
		}
	}
	l.saveState()
}

// repath points the state and indexes at renamed files; forget drops deleted ones.
func (l *Library) repath(moved map[string]string, drop bool) {
	look := map[string]string{}
	for o, n := range moved {
		look[pathKey(o)] = n
	}
	fix := func(m map[string]string) {
		for k, v := range m {
			if n, ok := look[pathKey(v)]; ok {
				if drop {
					delete(m, k)
				} else {
					m[k] = n
				}
			}
		}
	}
	if l.index != nil {
		fix(l.index)
	}
	for _, m := range l.folderIndex {
		fix(m)
	}
	for k, v := range l.state {
		p, ok := v.(string)
		if !ok || !strings.HasPrefix(k, trackPrefix) {
			continue
		}
		if n, ok := look[pathKey(p)]; ok {
			if drop {
				delete(l.state, k)
			} else {
				l.state[k] = n
			}
		}
	}
	l.saveState()
}
