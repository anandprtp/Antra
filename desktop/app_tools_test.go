package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"time"

	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/analyzer"
	"github.com/anandprtp/Antra/desktop/internal/availability"
)

func touch(t *testing.T, p string) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func noSep(t *testing.T, files []AnalyzerFile) {
	t.Helper()
	for _, f := range files {
		if strings.ContainsAny(f.Name, `/\`) || f.ID == "" {
			t.Fatalf("file %+v carries a path or no id", f)
		}
	}
}

func TestAnalyzerIDs(t *testing.T) {
	dir := t.TempDir()
	good := touch(t, filepath.Join(dir, "song.flac"))
	touch(t, filepath.Join(dir, "notes.txt"))
	os.Mkdir(filepath.Join(dir, "folder.flac"), 0o755)
	a := &App{}
	tl := a.tools()
	tl.pickFiles = func() ([]string, error) {
		return []string{good, filepath.Join(dir, "notes.txt"), "song.flac", filepath.Join(dir, "folder.flac"), filepath.Join(dir, "gone.mp3")}, nil
	}
	var got string
	tl.findFF = func() (string, error) { return "ff", nil }
	tl.analyze = func(_ context.Context, _, p string) (analyzer.Report, error) {
		got = p
		return analyzer.Report{Verdict: "lossless"}, nil
	}
	files := a.AnalyzerPick()
	if len(files) != 1 || files[0].Name != "song.flac" {
		t.Fatalf("issued %+v", files)
	}
	noSep(t, files)
	if r := a.Analyze(files[0].ID); r.Err != "" || r.Report.Verdict != "lossless" || got != good {
		t.Fatalf("analyze %+v path %q", r, got)
	}
	if r := a.Analyze("not-issued"); r.Err == "" || r.Report != nil {
		t.Fatalf("unknown id answered %+v", r)
	}
	if r := a.Analyze(good); r.Err == "" { // a path is not an id
		t.Fatal("a path was accepted as an id")
	}
	tl.findFF = func() (string, error) { return "", errors.New("none") }
	if r := a.Analyze(files[0].ID); !strings.Contains(r.Err, "FFmpeg") {
		t.Fatalf("no ffmpeg: %+v", r)
	}
	tl.findFF = func() (string, error) { return "ff", nil }
	tl.analyze = func(context.Context, string, string) (analyzer.Report, error) {
		return analyzer.Report{}, fmt.Errorf("decode %s failed", good)
	}
	if r := a.Analyze(files[0].ID); strings.Contains(r.Err, dir) {
		t.Fatalf("error leaks the path: %q", r.Err)
	}
}

func TestAnalyzerFolder(t *testing.T) {
	dir := t.TempDir()
	touch(t, filepath.Join(dir, "a.flac"))
	touch(t, filepath.Join(dir, "sub", "b.MP3"))
	touch(t, filepath.Join(dir, "sub", "cover.jpg"))
	a := &App{}
	a.tools().pickDir = func(string) (string, error) { return dir, nil }
	files := a.AnalyzerFolder()
	if len(files) != 2 {
		t.Fatalf("got %+v", files)
	}
	noSep(t, files)
	big := t.TempDir()
	for i := 0; i < maxFolderFiles+10; i++ {
		touch(t, filepath.Join(big, fmt.Sprintf("%03d.flac", i)))
	}
	a.tools().pickDir = func(string) (string, error) { return big, nil }
	if n := len(a.AnalyzerFolder()); n != maxFolderFiles {
		t.Fatalf("%d files, want the %d cap", n, maxFolderFiles)
	}
	a.tools().pickDir = func(string) (string, error) { return "", nil }
	if f := a.AnalyzerFolder(); f == nil || len(f) != 0 {
		t.Fatalf("cancel gave %v", f)
	}
}

func TestAnalyzerDroppedAndLocal(t *testing.T) {
	dir := t.TempDir()
	song := touch(t, filepath.Join(dir, "x.m4a"))
	a := &App{}
	a.setDroppedFiles([]string{song, filepath.Join(dir, "readme.md")})
	d := a.AnalyzerDropped()
	if len(d) != 1 || d[0].Name != "x.m4a" {
		t.Fatalf("dropped %+v", d)
	}
	noSep(t, d)
	if f := a.AnalyzerLocal("lib1"); f.ID != "" {
		t.Fatal("no resolver yet but got a file")
	}
	a.setLocalResolver(func(id string) (string, error) {
		if id == "lib1" {
			return song, nil
		}
		return "", errors.New("unknown")
	})
	if f := a.AnalyzerLocal("lib1"); f.ID == "" || f.Name != "x.m4a" {
		t.Fatalf("local %+v", f)
	}
	if f := a.AnalyzerLocal("nope"); f.ID != "" {
		t.Fatalf("unknown local id gave %+v", f)
	}
}

func TestCancelAnalyze(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	tl := a.tools()
	tl.findFF = func() (string, error) { return "ff", nil }
	started := make(chan struct{})
	tl.analyze = func(ctx context.Context, _, _ string) (analyzer.Report, error) {
		close(started)
		<-ctx.Done()
		return analyzer.Report{}, ctx.Err()
	}
	f := tl.issue([]string{touch(t, filepath.Join(dir, "a.wav"))})
	done := make(chan AnalyzeResult)
	go func() { done <- a.Analyze(f[0].ID) }()
	<-started
	a.CancelAnalyze()
	select {
	case r := <-done:
		if r.Err != "Cancelled." {
			t.Fatalf("got %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the run")
	}
}

var onePixelPNG = "data:image/png;base64," + base64.StdEncoding.EncodeToString(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 20)...))

func TestSaveAnalyzerPNG(t *testing.T) {
	dir := t.TempDir()
	a := &App{saveFile: func(_, name string) (string, error) {
		if name != "Mr_Brightside.png" {
			t.Errorf("default name %q", name)
		}
		return filepath.Join(dir, "out"), nil
	}}
	if _, err := a.SaveAnalyzerPNG("x", "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("GIF89a"))); err == nil {
		t.Fatal("non-PNG accepted")
	}
	name, err := a.SaveAnalyzerPNG("Mr/Brightside.flac", onePixelPNG)
	if err != nil || name != "out.png" {
		t.Fatalf("%q %v", name, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.png")); err != nil {
		t.Fatal(err)
	}
	a.saveFile = func(string, string) (string, error) { return "", nil }
	if name, err := a.SaveAnalyzerPNG("x", onePixelPNG); name != "" || err != nil {
		t.Fatalf("cancel: %q %v", name, err)
	}
}

// TestSaveAnalyzerPNGsPerFile (ruling T11-B): the folder is picked once per Save all run, then each PNG is sent
// and written alone. Each run has its own opaque token, so two overlapping runs never share a folder.
func TestSaveAnalyzerPNGsPerFile(t *testing.T) {
	dir, dir2 := t.TempDir(), t.TempDir()
	touch(t, filepath.Join(dir, "a.png")) // never overwritten
	a := &App{}
	if ok, err := a.SaveAnalyzerPNGInFolder("nope", "a.flac", onePixelPNG); ok || err == nil {
		t.Fatalf("saved with no folder chosen: %v %v", ok, err)
	}
	picks := 0
	a.tools().pickDir = func(string) (string, error) { picks++; return dir, nil }
	run, err := a.AnalyzerExportFolder()
	if run == "" || err != nil || strings.Contains(run, filepath.Base(dir)) {
		t.Fatalf("run %q %v", run, err)
	}
	a.tools().pickDir = func(string) (string, error) { return dir2, nil }
	run2, _ := a.AnalyzerExportFolder() // a second, overlapping run
	for _, it := range []struct{ Name, DataURL string }{{"a.flac", onePixelPNG}, {"../a.flac", onePixelPNG}} {
		if ok, err := a.SaveAnalyzerPNGInFolder(run, it.Name, it.DataURL); !ok || err != nil {
			t.Fatalf("%s: %v %v", it.Name, ok, err)
		}
	}
	if ok, err := a.SaveAnalyzerPNGInFolder(run2, "b.flac", onePixelPNG); !ok || err != nil {
		t.Fatalf("second run: %v %v", ok, err)
	}
	if ok, err := a.SaveAnalyzerPNGInFolder(run, "bad", "data:text/plain,hi"); ok || err == nil {
		t.Fatalf("not a PNG saved: %v %v", ok, err)
	}
	if picks != 1 {
		t.Fatalf("folder asked %d times", picks)
	}
	for _, f := range []string{"a (2).png", ".._a.png"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir2, "b.png")); err != nil {
		t.Errorf("second run's file not in its own folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "a.png")); err == nil {
		t.Error("first run wrote into the second run's folder")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.png")); string(b) != "x" {
		t.Fatal("existing file overwritten")
	}
	a.AnalyzerExportDone(run)
	if ok, _ := a.SaveAnalyzerPNGInFolder(run, "c.flac", onePixelPNG); ok {
		t.Fatal("saved after the run ended")
	}
	a.tools().pickDir = func(string) (string, error) { return "", nil }
	if r, _ := a.AnalyzerExportFolder(); r != "" {
		t.Fatal("cancel reported a run")
	}
}

func TestAlbumAvailabilityBinding(t *testing.T) {
	a := &App{}
	a.tools().lookup = func(context.Context, string) (availability.Availability, error) {
		return availability.Availability{}, availability.ErrUnsupported
	}
	if r := a.AlbumAvailability("x"); r.A != nil || !strings.Contains(r.Err, "album link") {
		t.Fatalf("%+v", r)
	}
	a.tools().lookup = func(context.Context, string) (availability.Availability, error) {
		return availability.Availability{Title: "T"}, nil
	}
	if r := a.AlbumAvailability("x"); r.A == nil || r.A.Title != "T" {
		t.Fatalf("%+v", r)
	}
}

// TestAnalyzeBounded: ten parallel Analyze calls never decode more than maxAnalyze at once,
// and a call still waiting for its turn honours CancelAnalyze.
func TestAnalyzeBounded(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	tl := a.tools()
	tl.findFF = func() (string, error) { return "ff", nil }
	var mu sync.Mutex
	cur, peak := 0, 0
	tl.analyze = func(context.Context, string, string) (analyzer.Report, error) {
		mu.Lock()
		cur++
		peak = max(peak, cur)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		cur--
		mu.Unlock()
		return analyzer.Report{}, nil
	}
	var ids []string
	for i := 0; i < 10; i++ {
		ids = append(ids, tl.issue([]string{touch(t, filepath.Join(dir, fmt.Sprintf("%d.flac", i)))})[0].ID)
	}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); a.Analyze(id) }()
	}
	wg.Wait()
	if peak > maxAnalyze || peak == 0 {
		t.Fatalf("%d decodes at once, bound is %d", peak, maxAnalyze)
	}

	block := make(chan struct{})
	tl.analyze = func(ctx context.Context, _, _ string) (analyzer.Report, error) {
		select {
		case <-block:
		case <-ctx.Done():
		}
		return analyzer.Report{}, ctx.Err()
	}
	res := make(chan AnalyzeResult, maxAnalyze+1)
	for i := 0; i <= maxAnalyze; i++ { // one more than the bound: the last one waits
		go func() { res <- a.Analyze(ids[i]) }()
	}
	time.Sleep(50 * time.Millisecond)
	a.CancelAnalyze()
	for i := 0; i <= maxAnalyze; i++ {
		select {
		case r := <-res:
			if r.Err != "Cancelled." {
				t.Fatalf("got %+v", r)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a waiting call did not honour CancelAnalyze")
		}
	}
	close(block)
}

// TestSaveAnalyzerPNGCollisionLoopEnds (M2): the " (N)" search stops on a stat error other than "not there"
// and gives up after a bounded number of names, instead of spinning forever. (A stat error other than
// "not there" cannot be produced portably here; the same return covers it.)
func TestSaveAnalyzerPNGCollisionLoopEnds(t *testing.T) {
	save := func(a *App, run, name string) (bool, error) {
		type res struct {
			ok  bool
			err error
		}
		ch := make(chan res, 1)
		go func() { ok, err := a.SaveAnalyzerPNGInFolder(run, name, onePixelPNG); ch <- res{ok, err} }()
		select {
		case r := <-ch:
			return r.ok, r.err
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the collision loop did not end", name)
			return false, nil
		}
	}
	dir := t.TempDir()
	a := &App{}
	a.tools().pickDir = func(string) (string, error) { return dir, nil }
	run, _ := a.AnalyzerExportFolder()
	touch(t, filepath.Join(dir, "a.png"))
	for i := 2; i <= 1000; i++ {
		touch(t, filepath.Join(dir, fmt.Sprintf("a (%d).png", i)))
	}
	if ok, err := save(a, run, "a.flac"); ok || err == nil {
		t.Errorf("1000 taken names: saved anyway (%v %v)", ok, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a (1001).png")); err == nil {
		t.Error("wrote past the bound")
	}
}
