package job

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestArtistImageWrittenOnceNotOverwritten(t *testing.T) {
	old := fetchArt
	defer func() { fetchArt = old }()
	calls := 0
	fetchArt = func(context.Context, *http.Client, string) ([]byte, error) { calls++; return pngBytes(), nil }
	root := t.TempDir()
	file := filepath.Join(root, "Artist", "Album", "01.flac")
	os.MkdirAll(filepath.Dir(file), 0o755)
	cfg := Config{Root: root, memo: &memo{}, Files: Files{ArtistImage: true, ArtistTemplate: "folder", LocalArtFormat: "jpg", JPEGQuality: 90}}
	if n := artistImageFile(context.Background(), cfg, "https://x/a.jpg", file); n != "" {
		t.Fatal(n)
	}
	img := filepath.Join(root, "Artist", "folder.jpg")
	st1, err := os.Stat(img)
	if err != nil {
		t.Fatal("not written")
	}
	os.WriteFile(img, []byte("mine"), 0o644)
	artistImageFile(context.Background(), cfg, "https://x/a.jpg", file)
	if b, _ := os.ReadFile(img); string(b) != "mine" || calls != 1 || st1.Size() == 0 {
		t.Fatalf("overwritten or refetched: %q calls %d", b, calls)
	}
}

func TestArtistImageSkips(t *testing.T) {
	old := fetchArt
	defer func() { fetchArt = old }()
	calls := 0
	fetchArt = func(context.Context, *http.Client, string) ([]byte, error) { calls++; return pngBytes(), nil }
	root := t.TempDir()
	flat := filepath.Join(root, "Album", "01.flac") // parent is the library root: no artist folder
	os.MkdirAll(filepath.Dir(flat), 0o755)
	cfg := Config{Root: root, memo: &memo{}, Files: Files{ArtistImage: true, LocalArtFormat: "jpg", JPEGQuality: 90}}
	artistImageFile(context.Background(), cfg, "https://x/a.jpg", flat)
	if calls != 0 {
		t.Fatal("flat layout fetched")
	}
	if _, err := os.Stat(filepath.Join(root, "folder.jpg")); err == nil {
		t.Fatal("wrote into the library root")
	}
	// finish with no URL or the option off fetches nothing
	deep := filepath.Join(root, "Ar", "Al", "01.mp3")
	os.MkdirAll(filepath.Dir(deep), 0o755)
	os.WriteFile(deep, []byte("x"), 0o644)
	var rec []string
	hooks(t, &rec)
	fetchArt = func(context.Context, *http.Client, string) ([]byte, error) { calls++; return pngBytes(), nil }
	finish(context.Background(), cfg, meta.Track{Title: "t"}, deep, "src", "", false)
	cfg.Files.ArtistImage = false
	finish(context.Background(), cfg, meta.Track{Title: "t", ArtistImageURL: "https://x/a.jpg"}, deep, "src", "", false)
	if calls != 0 {
		t.Fatal("fetched without URL or with option off")
	}
}
