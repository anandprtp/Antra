package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anandprtp/Antra/desktop/internal/analyzer"
	"github.com/anandprtp/Antra/desktop/internal/availability"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/fsutil"
)

// AnalyzerFile is a file the analyzer may open: an opaque id and a basename,
// never a path (the webview cannot send a path back, C7 rule).
type AnalyzerFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AnalyzeResult struct {
	Report *analyzer.Report `json:"report"`
	Err    string           `json:"err"`
}

type AvailabilityResult struct {
	A   *availability.Availability `json:"a"`
	Err string                     `json:"err"`
}

const (
	maxFolderFiles = 500
	maxIssued      = 10000
	maxPNGBytes    = 64 << 20
	maxAnalyze     = 1 // decodes at once: each may hold up to ~1 GiB (512 MiB PCM cap plus buffers)
)

var audioExt = map[string]bool{".flac": true, ".mp3": true, ".m4a": true, ".mp4": true, ".aac": true, ".alac": true,
	".wav": true, ".aif": true, ".aiff": true, ".ogg": true, ".oga": true, ".opus": true, ".wv": true, ".ape": true,
	".wma": true, ".mka": true, ".dsf": true, ".dff": true, ".caf": true}

// toolsState holds the analyzer's id map and seams. It lives beside App (app.go
// is not this task's file); the controller may move these into App at merge.
type toolsState struct {
	mu          sync.Mutex
	files       map[string]string // id -> absolute path, issued by Go only
	dropped     []AnalyzerFile
	exports     map[string]string // Save all run id -> folder, chosen by AnalyzerExportFolder
	exportOrder []string          // run ids, oldest first
	runs        map[int]context.CancelFunc
	slots       chan struct{} // at most maxAnalyze decodes at once, whatever the UI fires
	nextRun     int

	local     func(localID string) (string, error) // Downloaded Music id -> path (Task 4); nil = none yet
	pickFiles func() ([]string, error)             // nil = the native dialog
	pickDir   func(title string) (string, error)   // nil = the native dialog
	analyze   func(ctx context.Context, ff, path string) (analyzer.Report, error)
	lookup    func(ctx context.Context, link string) (availability.Availability, error)
	findFF    func() (string, error)
}

var (
	toolsMu  sync.Mutex
	toolsReg = map[*App]*toolsState{}
)

func (a *App) tools() *toolsState {
	toolsMu.Lock()
	defer toolsMu.Unlock()
	t := toolsReg[a]
	if t == nil {
		t = &toolsState{files: map[string]string{}, runs: map[int]context.CancelFunc{}, slots: make(chan struct{}, maxAnalyze)}
		toolsReg[a] = t
	}
	return t
}

// setLocalResolver wires Downloaded Music ids (Task 4) into AnalyzerLocal.
func (a *App) setLocalResolver(f func(localID string) (string, error)) {
	t := a.tools()
	t.mu.Lock()
	t.local = f
	t.mu.Unlock()
}

// usableAudio is an absolute, regular (not a link), audio-extension file.
func usableAudio(p string) bool {
	if !filepath.IsAbs(p) || !audioExt[strings.ToLower(filepath.Ext(p))] {
		return false
	}
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular()
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (t *toolsState) issue(paths []string) []AnalyzerFile {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []AnalyzerFile{}
	for _, p := range paths {
		if !usableAudio(p) {
			continue
		}
		if len(t.files) >= maxIssued {
			t.files = map[string]string{} // shortcut: ids issued long ago expire wholesale; fine for one session's picks
		}
		id := newID()
		t.files[id] = filepath.Clean(p)
		out = append(out, AnalyzerFile{ID: id, Name: filepath.Base(p)})
	}
	return out
}

func (a *App) AnalyzerPick() []AnalyzerFile {
	t := a.tools()
	pick := t.pickFiles
	if pick == nil {
		pick = func() ([]string, error) {
			return runtime.OpenMultipleFilesDialog(a.context(), runtime.OpenDialogOptions{Title: "Choose audio files",
				Filters: []runtime.FileFilter{{DisplayName: "Audio", Pattern: "*.flac;*.mp3;*.m4a;*.mp4;*.aac;*.wav;*.aif;*.aiff;*.ogg;*.opus;*.wv;*.ape;*.wma;*.mka;*.dsf;*.dff;*.caf"}}})
		}
	}
	paths, err := pick()
	if err != nil {
		return []AnalyzerFile{}
	}
	return t.issue(paths)
}

// AnalyzerFolder lists audio files under a chosen folder (no links followed), at most 500.
func (a *App) AnalyzerFolder() []AnalyzerFile {
	t := a.tools()
	dir, err := a.pickDir(t, "Choose a folder to analyse")
	if err != nil || dir == "" {
		return []AnalyzerFile{}
	}
	var paths []string
	errFull := errors.New("full")
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped
		}
		if d.Type().IsRegular() && audioExt[strings.ToLower(filepath.Ext(p))] {
			if paths = append(paths, p); len(paths) >= maxFolderFiles {
				return errFull
			}
		}
		return nil
	})
	return t.issue(paths)
}

func (a *App) pickDir(t *toolsState, title string) (string, error) {
	if t.pickDir != nil {
		return t.pickDir(title)
	}
	return runtime.OpenDirectoryDialog(a.context(), runtime.OpenDialogOptions{Title: title})
}

// setDroppedFiles keeps the audio files from the last Wails drop (Task 4's onFileDrop calls this).
func (a *App) setDroppedFiles(paths []string) {
	t := a.tools()
	if len(paths) > maxFolderFiles {
		paths = paths[:maxFolderFiles]
	}
	files := t.issue(paths)
	t.mu.Lock()
	t.dropped = files
	t.mu.Unlock()
}

func (a *App) AnalyzerDropped() []AnalyzerFile {
	t := a.tools()
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]AnalyzerFile{}, t.dropped...)
}

// AnalyzerLocal turns a Downloaded Music id into an analyzer file; empty when unknown.
func (a *App) AnalyzerLocal(localID string) AnalyzerFile {
	t := a.tools()
	t.mu.Lock()
	res := t.local
	t.mu.Unlock()
	if res == nil {
		return AnalyzerFile{}
	}
	p, err := res(localID)
	if err != nil {
		return AnalyzerFile{}
	}
	if f := t.issue([]string{p}); len(f) == 1 {
		return f[0]
	}
	return AnalyzerFile{}
}

// Analyze measures one issued file. Calls queue for one of maxAnalyze slots; CancelAnalyze stops them all.
func (a *App) Analyze(id string) AnalyzeResult {
	t := a.tools()
	t.mu.Lock()
	p, ok := t.files[id]
	analyze, find := t.analyze, t.findFF
	ctx, cancel := context.WithCancel(a.context())
	run := t.nextRun
	t.nextRun++
	t.runs[run] = cancel
	t.mu.Unlock()
	defer func() {
		cancel()
		t.mu.Lock()
		delete(t.runs, run)
		t.mu.Unlock()
	}()
	if !ok {
		return AnalyzeResult{Err: "That file is no longer available. Add it again."}
	}
	if find == nil {
		find = ffmpeg.Find
	}
	if analyze == nil {
		analyze = analyzer.Analyze
	}
	ff, err := find()
	if err != nil {
		return AnalyzeResult{Err: "The analyzer needs FFmpeg, which was not found."}
	}
	select { // wait for a slot; CancelAnalyze also stops a call still waiting
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	case <-ctx.Done():
		return AnalyzeResult{Err: "Cancelled."}
	}
	r, err := analyze(ctx, ff, p)
	if err != nil {
		if ctx.Err() != nil {
			return AnalyzeResult{Err: "Cancelled."}
		}
		msg := "Could not analyse this file: " + strings.ReplaceAll(err.Error(), p, filepath.Base(p))
		log.Printf("[analyzer] %s", msg)
		return AnalyzeResult{Err: msg}
	}
	return AnalyzeResult{Report: &r}
}

func (a *App) CancelAnalyze() {
	t := a.tools()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range t.runs {
		c()
	}
}

// pngBytes decodes a canvas data URL and checks it really is a PNG.
func pngBytes(dataURL string) ([]byte, error) {
	b64, ok := strings.CutPrefix(dataURL, "data:image/png;base64,")
	if !ok || len(b64) > maxPNGBytes*4/3+4 {
		return nil, errors.New("not a PNG image")
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return nil, errors.New("not a PNG image")
	}
	return b, nil
}

func pngName(name string) string {
	n := strings.TrimSpace(sanitizeName(strings.TrimSuffix(name, filepath.Ext(name))))
	if n == "" || n == "." || n == ".." {
		n = "spectrogram"
	}
	return n + ".png"
}

// SaveAnalyzerPNG asks where to save one spectrogram; it returns the saved file's
// name ("" when cancelled), never its path.
func (a *App) SaveAnalyzerPNG(name, dataURL string) (string, error) {
	b, err := pngBytes(dataURL)
	if err != nil {
		return "", err
	}
	p, err := a.askSave("Save spectrogram", pngName(name))
	if err != nil || p == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(p), ".png") {
		p += ".png"
	}
	if err := fsutil.WriteAtomic(p, b); err != nil {
		return "", err
	}
	return filepath.Base(p), nil
}

// maxExportRuns bounds the open Save all runs; the oldest is forgotten past it.
const maxExportRuns = 8

// AnalyzerExportFolder asks once for the folder one "Save all" run writes into and returns that run's
// opaque id ("" when cancelled). Go keeps the folder: the webview never holds its path, and overlapping
// runs never share one. AnalyzerExportDone ends the run.
func (a *App) AnalyzerExportFolder() (string, error) {
	t := a.tools()
	dir, err := a.pickDir(t, "Choose a folder for the spectrograms")
	if err != nil || dir == "" {
		return "", err
	}
	id := newID()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.exports == nil {
		t.exports = map[string]string{}
	}
	if len(t.exportOrder) >= maxExportRuns { // shortcut: a run abandoned without Done is dropped oldest first
		delete(t.exports, t.exportOrder[0])
		t.exportOrder = t.exportOrder[1:]
	}
	t.exports[id] = dir
	t.exportOrder = append(t.exportOrder, id)
	return id, nil
}

// AnalyzerExportDone forgets a Save all run's folder.
func (a *App) AnalyzerExportDone(run string) {
	t := a.tools()
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.exports, run)
	for i, id := range t.exportOrder {
		if id == run {
			t.exportOrder = append(t.exportOrder[:i:i], t.exportOrder[i+1:]...)
			break
		}
	}
}

// SaveAnalyzerPNGInFolder writes one PNG into the folder of the given Save all run, never
// overwriting a file already there (ruling T11-B: one data URL in flight at a time).
func (a *App) SaveAnalyzerPNGInFolder(run, name, dataURL string) (bool, error) {
	t := a.tools()
	t.mu.Lock()
	dir := t.exports[run]
	t.mu.Unlock()
	if dir == "" {
		return false, errors.New("no folder chosen")
	}
	b, err := pngBytes(dataURL)
	if err != nil {
		return false, err
	}
	name = pngName(name)
	p := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); err != nil {
			if !errors.Is(err, fs.ErrNotExist) { // a folder we cannot search, a name too long: never spin
				return false, err
			}
			break
		}
		if i > 1000 {
			return false, errors.New("too many files with this name")
		}
		p = filepath.Join(dir, strings.TrimSuffix(name, ".png")+" ("+strconv.Itoa(i)+").png")
	}
	if err := fsutil.WriteAtomic(p, b); err != nil {
		return false, err
	}
	return true, nil
}

// AlbumAvailability looks a Spotify or Deezer album link up.
func (a *App) AlbumAvailability(link string) AvailabilityResult {
	t := a.tools()
	look := t.lookup
	if look == nil {
		look = availability.Lookup
	}
	r, err := look(a.context(), link)
	if err != nil {
		if errors.Is(err, availability.ErrUnsupported) {
			return AvailabilityResult{Err: "Paste a Spotify or Deezer album link."}
		}
		log.Printf("[availability] %v", err)
		return AvailabilityResult{Err: err.Error()}
	}
	return AvailabilityResult{A: &r}
}
