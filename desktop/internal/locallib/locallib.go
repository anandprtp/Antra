// Package locallib scans the music folder for Downloaded Music and serves its
// audio and artwork to the webview through opaque ids. The webview never holds a path.
package locallib

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

// Release is one album or playlist found in the library.
type Release struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // album | playlist
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Year    string `json:"year"`
	ArtID   string `json:"art_id"`
	Tracks  int    `json:"tracks"`
	AddedAt int64  `json:"added_at"`
}

// LocalTrack is one file of a release.
type LocalTrack struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Artist    string  `json:"artist"`
	Album     string  `json:"album"`
	Track     int     `json:"track"`
	Disc      int     `json:"disc"`
	DurationS float64 `json:"duration_s"` // 0: reading it needs a decode, which a library list does not do
	AudioID   string  `json:"audio_id"`
	HasLyrics bool    `json:"has_lyrics"`
	HasSynced bool    `json:"has_synced"`
}

// Line is one timed lyric line.
type Line struct {
	Ms   int    `json:"ms"`
	Text string `json:"text"`
}

var (
	audioExt = map[string]string{".flac": "audio/flac", ".m4a": "audio/mp4", ".mp3": "audio/mpeg", ".wav": "audio/wav", ".aif": "audio/aiff", ".aiff": "audio/aiff", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".aac": "audio/aac", ".alac": "audio/mp4", ".mp4": "audio/mp4"}
	imageExt = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif"}
	artNames = []string{"cover", "folder", "front", "artwork", "album", "thumb"}
	discRe   = regexp.MustCompile(`(?i)^CD\d+$`)
	// ErrBadID is returned for an id this index did not issue.
	ErrBadID = errors.New("unknown id")
)

type entry struct {
	rel      string // slash path under the root; for embedded art, the audio file
	embedded bool
	release  *rel
}

// rel is what a release id maps to.
type rel struct {
	kind  string
	path  string   // dir, or the .m3u8 file
	files []string // for an .m3u8 release; "" for a dir
	m3u8  bool
}

// Index remembers which ids it handed out. Ids are salted, so they are not derivable from a path.
type Index struct {
	mu      sync.Mutex
	salt    []byte
	entries map[string]entry
}

func NewIndex() *Index {
	s := make([]byte, 16)
	_, _ = rand.Read(s)
	return &Index{salt: s, entries: map[string]entry{}}
}

var def = NewIndex()

// Scan lists albums and playlists under root and issues ids for them.
func Scan(root string, p naming.Prefs) ([]Release, error) { return def.Scan(root, p) }

// Tracks lists a release's files, tagged where tags exist.
func Tracks(root, releaseID string) ([]LocalTrack, error) { return def.Tracks(root, releaseID) }

func (x *Index) id(kind, key string) string {
	h := sha256.Sum256(append(append([]byte{}, x.salt...), kind+"\x00"+key...))
	return hex.EncodeToString(h[:16])
}

func (x *Index) put(kind, key string, e entry) string {
	id := x.id(kind, key)
	x.mu.Lock()
	x.entries[id] = e
	x.mu.Unlock()
	return id
}

func (x *Index) get(id string) (entry, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	e, ok := x.entries[id]
	return e, ok
}

func isAudio(name string) bool { _, ok := audioExt[strings.ToLower(filepath.Ext(name))]; return ok }
func isImage(name string) bool { _, ok := imageExt[strings.ToLower(filepath.Ext(name))]; return ok }

func isDir(p string) bool { fi, err := os.Lstat(p); return err == nil && fi.IsDir() }

func subDirs(dir string) []string {
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		if e.IsDir() { // DirEntry.IsDir is false for a symlink: links are never followed
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// audioFiles are the regular audio files under dir (symlinks skipped), sorted.
func audioFiles(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && isAudio(d.Name()) {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func hasDirect(dir string) bool {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.Type().IsRegular() && isAudio(e.Name()) {
			return true
		}
	}
	return false
}

func manifest(root, name string) bool {
	for _, ext := range []string{".m3u", ".m3u8"} {
		if fi, err := os.Stat(filepath.Join(root, name+ext)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

func allDisc(dirs []string) bool {
	for _, d := range dirs {
		if !discRe.MatchString(filepath.Base(d)) {
			return false
		}
	}
	return len(dirs) > 0
}

// albumDirs finds release folders: a folder with audio directly in it, or a folder whose
// children are only CD1/CD2 disc folders. Anything else is searched deeper (artist/album).
func albumDirs(dir string, depth int, isRoot bool, root string) []string {
	var out []string
	for _, d := range subDirs(dir) {
		name := filepath.Base(d)
		if isRoot && (strings.EqualFold(name, "Playlists") || manifest(root, name)) {
			continue
		}
		if hasDirect(d) {
			out = append(out, d)
			continue
		}
		var kids []string
		for _, k := range subDirs(d) {
			if len(audioFiles(k)) > 0 {
				kids = append(kids, k)
			}
		}
		switch {
		case len(kids) == 0:
		case allDisc(kids):
			out = append(out, d)
		case depth < 3:
			out = append(out, albumDirs(d, depth+1, false, root)...)
		}
	}
	return out
}

// Scan: see the package-level Scan.
func (x *Index) Scan(root string, _ naming.Prefs) ([]Release, error) {
	if root == "" {
		return nil, errors.New("no music folder")
	}
	if !isDir(root) {
		return nil, errors.New("music folder not found")
	}
	var out []Release
	add := func(kind, dir string, files []string, m3u8 bool) {
		if len(files) == 0 {
			return
		}
		r := &rel{kind: kind, path: dir, files: files, m3u8: m3u8}
		key := mustRel(root, dir)
		rls := Release{Kind: kind, Tracks: len(files), AddedAt: newest(files)}
		rls.Title, rls.Artist, rls.Year = names(root, dir, kind, m3u8)
		rls.ID = x.put("r", key, entry{rel: key, release: r})
		rls.ArtID = x.art(root, dir, files, m3u8)
		out = append(out, rls)
	}
	for _, d := range albumDirs(root, 0, true, root) {
		add("album", d, audioFiles(d), false)
	}
	seen := map[string]bool{}
	pl := filepath.Join(root, "Playlists")
	for _, d := range subDirs(pl) {
		seen[strings.ToLower(filepath.Base(d))] = true
		add("playlist", d, audioFiles(d), false)
	}
	es, _ := os.ReadDir(root)
	for _, e := range es {
		n := e.Name()
		if e.IsDir() && manifest(root, n) && !strings.EqualFold(n, "Playlists") {
			seen[strings.ToLower(n)] = true
			add("playlist", filepath.Join(root, n), audioFiles(filepath.Join(root, n)), false)
		}
	}
	for _, e := range es {
		n := e.Name()
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(n), ".m3u8") && !seen[strings.ToLower(strings.TrimSuffix(n, filepath.Ext(n)))] {
			add("playlist", filepath.Join(root, n), m3uFiles(root, filepath.Join(root, n)), true)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := strings.ToLower(out[i].Artist), strings.ToLower(out[j].Artist); a != b {
			return a < b
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out, nil
}

func mustRel(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

func newest(files []string) int64 {
	var t int64
	for _, f := range files {
		if fi, err := os.Lstat(f); err == nil && fi.ModTime().Unix() > t {
			t = fi.ModTime().Unix()
		}
	}
	return t
}

// m3uFiles reads the audio paths of a playlist file; entries that leave the library, are missing or are not audio are dropped.
func m3uFiles(root, m3u string) []string {
	f, err := os.Open(m3u)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		ln := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\xef\xbb\xbf"))
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		p := filepath.FromSlash(ln)
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(m3u), p)
		}
		p = filepath.Clean(p)
		if r, err := filepath.Rel(root, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			continue
		}
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() && isAudio(p) {
			out = append(out, p)
		}
	}
	return out
}

func names(root, dir, kind string, m3u8 bool) (title, artist, year string) {
	base := filepath.Base(dir)
	if m3u8 {
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}
	year, title = splitYear(base)
	if title == "" {
		title = base
	}
	if kind == "album" {
		if parent := filepath.Dir(dir); filepath.Clean(parent) != filepath.Clean(root) && !strings.EqualFold(filepath.Base(parent), "Albums") {
			artist = filepath.Base(parent)
		}
	} else {
		artist = "Playlist"
	}
	return
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// splitYear reads "Title (2019)", "2019 - Title" and "(2019) Title".
func splitYear(t string) (year, title string) {
	t = strings.TrimSpace(t)
	if i := strings.LastIndex(t, "("); i > 0 && strings.HasSuffix(t, ")") {
		if c := strings.TrimSpace(t[i+1 : len(t)-1]); len(c) == 4 && digits(c) {
			return c, strings.TrimSpace(t[:i])
		}
	}
	if len(t) >= 7 && digits(t[:4]) {
		if rest := strings.TrimLeft(strings.TrimSpace(t[4:]), "-–— "); rest != "" {
			return t[:4], rest
		}
	}
	if strings.HasPrefix(t, "(") && len(t) >= 7 && strings.Index(t, ")") == 5 {
		if c, rest := t[1:5], strings.TrimSpace(t[6:]); digits(c) && rest != "" {
			return c, rest
		}
	}
	return "", t
}

// art issues an image id: a folder image if there is one, else the first track's embedded cover.
func (x *Index) art(root, dir string, files []string, m3u8 bool) string {
	if !m3u8 {
		if img := findArt(dir); img != "" {
			k := mustRel(root, img)
			return x.put("i", k, entry{rel: k})
		}
	}
	for _, f := range files[:min(len(files), 1)] {
		if fl, err := tag.Read(f); err == nil && fl.Cover != nil && len(fl.Cover.Data) > 0 {
			k := mustRel(root, f)
			return x.put("e", k, entry{rel: k, embedded: true})
		}
	}
	return ""
}

func findArt(dir string) string {
	es, _ := os.ReadDir(dir)
	for _, n := range artNames {
		for _, e := range es {
			if e.Type().IsRegular() && isImage(e.Name()) && strings.EqualFold(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), n) {
				return filepath.Join(dir, e.Name())
			}
		}
	}
	for _, e := range es {
		if e.Type().IsRegular() && isImage(e.Name()) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// Tracks: see the package-level Tracks.
func (x *Index) Tracks(root, releaseID string) ([]LocalTrack, error) {
	e, ok := x.get(releaseID)
	if !ok || e.release == nil {
		return nil, ErrBadID
	}
	r := e.release
	files := r.files
	if !r.m3u8 {
		files = audioFiles(r.path) // re-read: files may have changed since the scan
	}
	out := make([]LocalTrack, 0, len(files))
	for _, f := range files {
		t := fallback(filepath.Base(f))
		t.Album = strings.TrimSuffix(filepath.Base(r.path), filepath.Ext(r.path))
		if fl, err := tag.Read(f); err == nil {
			if fl.Title != "" {
				t.Title = fl.Title
			}
			if len(fl.Artists) > 0 {
				t.Artist = strings.Join(fl.Artists, ", ")
			} else if len(fl.AlbumArtists) > 0 {
				t.Artist = strings.Join(fl.AlbumArtists, ", ")
			}
			if fl.Album != "" {
				t.Album = fl.Album
			}
			if fl.Track > 0 {
				t.Track = fl.Track
			}
			if fl.Disc > 0 {
				t.Disc = fl.Disc
			}
			t.HasLyrics = fl.Lyrics != "" || fl.SyncedLyrics != ""
			t.HasSynced = len(lyrics.SYLTFrames(syncedText(fl))) > 0
		}
		k := mustRel(root, f)
		t.ID = x.put("a", k, entry{rel: k})
		t.AudioID = t.ID
		out = append(out, t)
	}
	sortTracks(out)
	return out, nil
}

func syncedText(f tag.Fields) string {
	if f.SyncedLyrics != "" {
		return f.SyncedLyrics
	}
	return f.Lyrics // some taggers keep LRC in the plain field
}

// fallback reads "07 - Title" and "203 - Title" (disc 2, track 3) from a file name.
func fallback(name string) LocalTrack {
	base := strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name)))
	var t LocalTrack
	if l, r, ok := strings.Cut(base, " - "); ok {
		l, r = strings.TrimSpace(l), strings.TrimSpace(r)
		if len(l) >= 2 && digits(l[:2]) {
			t.Title = r
			n, _ := strconv.Atoi(l)
			if n >= 100 {
				t.Disc, t.Track = n/100, n%100
			} else {
				t.Track = n
			}
			return t
		}
	}
	t.Title = base
	return t
}

// sortTracks orders by disc then track only when every file has both; otherwise path order stands.
func sortTracks(ts []LocalTrack) {
	for _, t := range ts {
		if t.Track <= 0 {
			return
		}
	}
	sort.SliceStable(ts, func(i, j int) bool {
		if ts[i].Disc != ts[j].Disc {
			return ts[i].Disc < ts[j].Disc
		}
		return ts[i].Track < ts[j].Track
	})
}

// Lyrics returns the lyrics embedded in a track: timed lines if any, else plain text.
func (x *Index) Lyrics(root, trackID string) (synced []Line, plain string, err error) {
	p, err := x.path(root, trackID, "a")
	if err != nil {
		return nil, "", err
	}
	f, err := tag.Read(p)
	if err != nil {
		return nil, "", nil // not tagged: no lyrics, not an error
	}
	for _, fr := range lyrics.SYLTFrames(syncedText(f)) {
		synced = append(synced, Line{fr.Ms, fr.Text})
	}
	if len(synced) == 0 {
		plain = f.Lyrics
	}
	return synced, plain, nil
}

// Path resolves a release or track id to an absolute path, confined to root. For ShowInFolder.
func (x *Index) Path(root, id string) (string, error) { return x.path(root, id, "") }

func (x *Index) path(root, id, want string) (string, error) {
	e, ok := x.get(id)
	if !ok {
		return "", ErrBadID
	}
	if e.release != nil {
		if want != "" {
			return "", ErrBadID
		}
		rp, err := filepath.Abs(root)
		if err != nil || !within(rp, e.release.path) || !plainDirs(rp, filepath.Dir(e.release.path)) {
			return "", ErrBadID
		}
		if fi, err := os.Lstat(e.release.path); err != nil || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return "", ErrBadID
		}
		return e.release.path, nil
	}
	p, ok := confine(root, e.rel)
	if !ok {
		return "", ErrBadID
	}
	return p, nil
}

// confine joins rel to root and accepts the result only if it is a regular file (not a link)
// whose real location is still inside the root's real location.
func confine(root, rel string) (string, bool) {
	if root == "" || rel == "" {
		return "", false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", false
		}
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	p := filepath.Join(rootAbs, filepath.FromSlash(rel))
	if r, err := filepath.Rel(rootAbs, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", false
	}
	if !plainDirs(rootAbs, filepath.Dir(p)) {
		return "", false
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	realP, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", false
	}
	realRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", false
	}
	if r, err := filepath.Rel(realRoot, realP); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", false
	}
	return p, true
}

func within(root, p string) bool {
	r, err := filepath.Rel(root, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// plainDirs reports whether every directory from root down to dir is a real directory.
// EvalSymlinks does not follow Windows junctions (Go 1.23+), which Lstat reports as irregular, so each
// component is checked itself. shortcut: the file is still opened after this check, a swap in between wins the race.
func plainDirs(root, dir string) bool {
	if !within(root, dir) {
		return false
	}
	r, _ := filepath.Rel(root, dir)
	cur := root
	for _, part := range strings.Split(r, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil || !fi.IsDir() || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
	}
	return true
}
