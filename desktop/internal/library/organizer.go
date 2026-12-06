package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

// Options are the library settings (Settings-table names in comments).
type Options struct {
	Root         string
	Naming       naming.Prefs
	Conflict     string // filename_conflict_behavior; "" = Naming's
	LibraryMode  string // library_mode: smart_dedup | full_albums
	PlaylistMode string // playlist_storage_mode: playlist_folder | library
	Renumber     bool   // playlist_renumber; the setting defaults to true, the zero value here is false: set it
	Prune        string // playlist_prune_orphans: ask | auto | off
}

// Library is the organizer of one library root. A Library from New (C2) only
// knows the fixed RelPath layout; one from Open uses the templates and the
// identity index.
type Library struct {
	root string
	org  bool
	o    Options

	mu          sync.Mutex
	state       map[string]any               // the .antra_state.json content
	index       map[string]string            // identity key -> path; nil until first needed
	pathISRC    map[string]string            // pathKey -> upper-case ISRC
	folderIndex map[string]map[string]string // playlist folder pathKey -> identity key -> path
	noSave      bool                         // a corrupt state file could not be moved aside
}

func New(root string) *Library { return &Library{root: root} }

func pick(v string, ok ...string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, o := range ok {
		if v == o {
			return v
		}
	}
	return ok[0]
}

// Open loads the state of the library at o.Root; the identity index is built
// on first use. Unknown option values mean their defaults.
func Open(o Options) (*Library, error) {
	if strings.TrimSpace(o.Root) == "" {
		return nil, errors.New("library: no root folder")
	}
	o.Root = absPath(o.Root)
	if err := os.MkdirAll(fsutil.Long(o.Root), 0o755); err != nil {
		return nil, err
	}
	if o.Conflict != "" {
		o.Naming.FilenameConflictBehavior = o.Conflict
	}
	o.Naming = naming.Normalize(o.Naming)
	o.Conflict = o.Naming.FilenameConflictBehavior
	o.LibraryMode = pick(o.LibraryMode, "smart_dedup", "full_albums")
	o.PlaylistMode = pick(o.PlaylistMode, "playlist_folder", "library")
	o.Prune = pick(o.Prune, "ask", "auto", "off")
	l := &Library{root: o.Root, org: true, o: o, pathISRC: map[string]string{}, folderIndex: map[string]map[string]string{}}
	l.loadState()
	return l, nil
}

func extOf(out naming.Output) (string, error) {
	e := strings.ToLower(out.Ext)
	if e != "" && !strings.HasPrefix(e, ".") {
		e = "." + e
	}
	return e, checkExt(e)
}

var (
	yearStrip = []*regexp.Regexp{
		regexp.MustCompile(`^\d{4}\s*[-–—]\s*`),
		regexp.MustCompile(`^\(\d{4}\)\s*`),
		regexp.MustCompile(`\s*\(\d{4}\)$`),
		regexp.MustCompile(`\s*[-–—]\s*\d{4}$`),
	}
)

// variantFolder finds an existing folder under parent holding the same album
// with another year ("2010 - X" when "2011 - X" is wanted).
func variantFolder(parent, leaf string) string {
	album := leaf
	for _, re := range yearStrip {
		album = re.ReplaceAllString(album, "")
	}
	album = strings.TrimSpace(album)
	if album == "" {
		return ""
	}
	q := regexp.QuoteMeta(album)
	pats := []*regexp.Regexp{
		regexp.MustCompile(`(?i)^` + q + `(?:\s*\(\d{4}\))?$`),
		regexp.MustCompile(`(?i)^\(\d{4}\)\s*` + q + `$`),
		regexp.MustCompile(`(?i)^\d{4}\s*[-–—]\s*` + q + `$`),
	}
	es, err := os.ReadDir(fsutil.Long(parent))
	if err != nil {
		return ""
	}
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		for _, p := range pats {
			if p.MatchString(e.Name()) {
				return filepath.Join(parent, e.Name())
			}
		}
	}
	return ""
}

func (l *Library) albumDir(t meta.Track, out naming.Output) string {
	segs := naming.FolderPath(t, l.o.Naming, out)
	if segs == nil {
		return l.root // flat: never a disc folder at the root
	}
	dir := filepath.Join(append([]string{l.root}, segs...)...)
	if !exists(dir) {
		if v := variantFolder(filepath.Dir(dir), segs[len(segs)-1]); v != "" {
			dir = v
		}
	}
	if d := naming.DiscFolder(t, l.o.Naming); d != "" {
		dir = filepath.Join(dir, d)
	}
	return dir
}

func (l *Library) playlistDir(name string) string {
	return filepath.Join(l.root, naming.SanitizeSegment(name, l.o.Naming.IllegalCharacterReplacement, 80))
}

func (l *Library) playlistFolderMode(t meta.Track) bool {
	return t.PlaylistName != "" && l.o.PlaylistMode != "library"
}

// placement is the folder and stem (no extension) this track should have.
func (l *Library) placement(t meta.Track, out naming.Output) (string, string) {
	p := l.o.Naming
	switch {
	case l.playlistFolderMode(t):
		return l.playlistDir(t.PlaylistName), naming.PlaylistStem(t, p, out)
	case t.Kind == "track" && p.SingleTrackStructure == "file":
		return l.root, naming.SingleStem(t, p, out)
	case t.Kind == "track":
		return l.albumDir(t, out), naming.SingleStem(t, p, out)
	}
	return l.albumDir(t, out), naming.TrackStem(t, p, out)
}

func (l *Library) counter(base, ext string) string {
	for n := 2; ; n++ {
		b := base + " (" + strconv.Itoa(n) + ")"
		taken := false
		for _, e := range audioExts {
			if exists(b + e) {
				taken = true
				break
			}
		}
		if !taken {
			return b + ext
		}
	}
}

func baseKey(p string) string { return pathKey(strings.TrimSuffix(p, filepath.Ext(p))) }

// Target says where t goes. skip means "do not download": existing is the
// file already in the library. With tag_only, path is set to existing when that
// file sits at this request's own name and may be re-tagged; a match filed
// under another release is left alone. Otherwise path is where to place it and
// existing is the file it will replace (overwrite only).
func (l *Library) Target(t meta.Track, out naming.Output) (path, existing string, skip bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.target(t, out)
}

func (l *Library) target(t meta.Track, out naming.Output) (string, string, bool, error) {
	ext, err := extOf(out)
	if err != nil {
		return "", "", false, err
	}
	dir, stem := l.placement(t, out)
	base := filepath.Join(dir, stem)
	conflict := l.o.Conflict
	retag := func(p string) string {
		// tag_only re-tags only a file at our own name. tag.Write replaces the file,
		// so a hard-linked playlist copy is split off rather than rewriting the album file.
		if conflict == "tag_only" && baseKey(p) == pathKey(base) && isAudio(p) {
			return p
		}
		return ""
	}
	if l.o.LibraryMode != "full_albums" && (conflict == "skip" || conflict == "tag_only") {
		l.buildIndex()
		for _, k := range l.trackKeys(t) {
			if p := l.index[k]; p != "" && exists(p) && !l.differentRecording(t, p) {
				return retag(p), p, true, nil
			}
		}
	}
	var found []string
	for _, e := range audioExts {
		if exists(base + e) {
			found = append(found, base+e)
		}
	}
	if len(found) == 0 {
		return base + ext, "", false, nil
	}
	switch conflict {
	case "overwrite":
		// existing is only the file Place will replace (same extension); a file
		// with another extension stays and is not reported, so nobody deletes it on that basis.
		ex := ""
		if exists(base + ext) {
			ex = base + ext
		}
		return base + ext, ex, false, nil
	case "append_counter":
		return l.counter(base, ext), "", false, nil
	}
	// skip / tag_only with a file at our name: a second copy only when every
	// such file is positively a different recording (BUG-3: unknown is not different).
	unknown := ""
	for _, f := range found {
		switch l.fileVerdict(t, f) {
		case 1:
			l.markDone(t, f)
			return retag(f), f, true, nil
		case 0:
			if unknown == "" {
				unknown = f
			}
		}
	}
	if unknown != "" {
		return retag(unknown), unknown, true, nil
	}
	return l.counter(base, ext), "", false, nil
}

// PlaceOut moves a finished .part to its target. It never replaces a file
// unless the conflict behaviour is overwrite, and records the placed file in
// the state and index for the rest of the run. Tagging is the caller's job.
// shortcut: named PlaceOut while job.Placer still needs C2's Place(ext); Task 9 renames it.
func (l *Library) PlaceOut(ctx context.Context, t meta.Track, partPath string, out naming.Output) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ext, err := extOf(out)
	if err != nil {
		return "", err
	}
	final, _, skip, err := l.target(t, out)
	if err != nil {
		return "", err
	}
	if skip {
		return "", fmt.Errorf("library: %q is already in the library", t.Title)
	}
	in, err := os.Open(fsutil.Long(partPath))
	if err != nil {
		return "", err
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(in, head)
	in.Close()
	if k := media.Sniff(head[:n]); k != wantKind[ext] {
		return "", fmt.Errorf("library: body is %s, not %s", k, ext)
	}
	if err := os.MkdirAll(fsutil.Long(filepath.Dir(final)), 0o755); err != nil {
		return "", err
	}
	if err := syncPath(fsutil.Long(partPath)); err != nil {
		return "", err
	}
	if l.o.Conflict == "overwrite" && exists(final) {
		if err := renameFile(fsutil.Long(partPath), fsutil.Long(final)); err != nil { // atomic replace
			return "", err
		}
	} else {
		for try := 0; ; try++ {
			err = publish(fsutil.Long(partPath), fsutil.Long(final))
			if err == nil {
				break
			}
			if !errors.Is(err, errExists) || l.o.Conflict != "append_counter" || try == 5 {
				return "", err
			}
			if final, _, _, err = l.target(t, out); err != nil { // the name just went: take the next number
				return "", err
			}
		}
		if err := os.Remove(fsutil.Long(partPath)); err != nil && !errors.Is(err, os.ErrNotExist) {
			l.markDone(t, final)
			return final, err
		}
	}
	l.markDone(t, final)
	return final, nil
}

// renameFile is os.Rename; a var so a test can inject a failure.
var renameFile = os.Rename
