package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

var tr = trk("Song", "A", "Alb", "USABC1234567", 3)

// partFor writes body at tk's target + ".part" and returns that path.
func partFor(t *testing.T, l *Library, tk meta.Track, ext string, body []byte) string {
	t.Helper()
	p, _, skip, err := l.Target(tk, naming.Output{Ext: ext})
	if err != nil || skip {
		t.Fatalf("target %v skip=%v", err, skip)
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p+".part", body, 0o644); err != nil {
		t.Fatal(err)
	}
	return p + ".part"
}

func tiny(t *testing.T) []byte {
	b, err := os.ReadFile("testdata/tiny.flac")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPlaceConcurrent(t *testing.T) {
	l := mustOpen(t, opts(t.TempDir()))
	p := partFor(t, l, tr, ".flac", tiny(t))
	ps := [2]string{p + "a", p + "b"}
	for _, q := range ps {
		os.WriteFile(q, tiny(t), 0o644)
	}
	os.Remove(p)
	errs := make(chan error, 2)
	for _, q := range ps {
		go func(q string) { _, err := l.Place(context.Background(), tr, q, outFLAC); errs <- err }(q)
	}
	n := 0
	for range ps {
		if <-errs == nil {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d succeeded", n)
	}
}

func TestPlaceMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	l := mustOpen(t, opts(t.TempDir()))
	final, err := l.Place(context.Background(), tr, partFor(t, l, tr, ".flac", tiny(t)), outFLAC)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(final); st.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
}

func TestPlaceSyncsBeforePublishAndPartRemoval(t *testing.T) {
	l := mustOpen(t, opts(t.TempDir()))
	p := partFor(t, l, tr, ".flac", tiny(t))
	final, _, _, _ := l.Target(tr, outFLAC)
	old := syncPath
	defer func() { syncPath = old }()
	calls := 0
	syncPath = func(tmp string) error {
		calls++
		if _, err := os.Stat(p); err != nil {
			t.Error(".part gone before sync")
		}
		if _, err := os.Stat(final); err == nil {
			t.Error("final published before sync")
		}
		return old(tmp)
	}
	if _, err := l.Place(context.Background(), tr, p, outFLAC); err != nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestTidyRemovesOnlyEmptyFolders(t *testing.T) {
	root := t.TempDir()
	l := mustOpen(t, opts(root))
	p := partFor(t, l, tr, ".flac", tiny(t))
	os.Remove(p)
	l.Tidy(tr)
	es, _ := os.ReadDir(root)
	for _, e := range es {
		if e.IsDir() {
			t.Fatalf("empty folder left: %s", e.Name())
		}
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal("root removed")
	}
	p = partFor(t, l, tr, ".flac", tiny(t)) // a folder with a file in it stays
	l.Tidy(tr)
	if _, err := os.Stat(p); err != nil {
		t.Fatal("non-empty folder removed")
	}
}

func TestOtherFormatsAndWrongBody(t *testing.T) {
	bodies := map[string][]byte{
		".m4a":  []byte("\x00\x00\x00\x18ftypM4A xxxxxxxx"),
		".opus": []byte("OggSxxxxxxxxxxxx"),
		".mp3":  []byte("ID3\x04xxxxxxxxxxxx"),
	}
	for ext, body := range bodies {
		l := mustOpen(t, opts(t.TempDir())) // one per format: a file at the same name is a skip
		if _, err := l.Place(context.Background(), tr, partFor(t, l, tr, ext, body), naming.Output{Ext: ext}); err != nil {
			t.Fatalf("%s: %v", ext, err)
		}
	}
	l := mustOpen(t, opts(t.TempDir()))
	p := partFor(t, l, tr, ".m4a", bodies[".mp3"])
	if _, err := l.Place(context.Background(), tr, p, naming.Output{Ext: ".m4a"}); err == nil {
		t.Fatal("MP3 named .m4a accepted")
	}
}

func TestBadExtension(t *testing.T) {
	l := mustOpen(t, opts(t.TempDir()))
	for _, ext := range []string{"", "flac", ".wav", "../x"} {
		if _, _, _, err := l.Target(tr, naming.Output{Ext: ext}); err == nil && ext != "flac" {
			t.Fatalf("%q accepted", ext)
		}
	}
}

func TestPublishFallbackGoesThroughTemp(t *testing.T) {
	// No hard links (FAT/exFAT): the copy must never sit at the final name
	// until it is complete, and a failure must leave nothing behind.
	oldLink, oldRen := linkFile, renameFile
	defer func() { linkFile, renameFile = oldLink, oldRen }()
	linkFile = func(string, string) error { return errors.New("no hard links") }
	dir := t.TempDir()
	src, final := filepath.Join(dir, "a.part"), filepath.Join(dir, "01 - A.flac")
	if err := os.WriteFile(src, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	var sawFinal bool
	renameFile = func(a, b string) error {
		_, err := os.Lstat(b)
		sawFinal = sawFinal || err == nil
		return errors.New("killed")
	}
	if publish(src, final) == nil {
		t.Fatal("failed rename reported success")
	}
	es, _ := os.ReadDir(dir)
	if sawFinal || len(es) != 1 {
		t.Fatalf("final present during copy=%v, dir=%d entries (want only the source)", sawFinal, len(es))
	}
	renameFile = oldRen
	if err := publish(src, final); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(final); string(b) != "audio" {
		t.Fatalf("final=%q", b)
	}
	if es, _ := os.ReadDir(dir); len(es) != 2 {
		t.Fatalf("temp left behind: %d entries", len(es))
	}
	if !errors.Is(publish(src, final), errExists) {
		t.Fatal("existing final not refused")
	}
}
