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

// A track with no picture of its own (any non-Deezer link) asks ArtistPicture by the album artist, as v2 searched
// Deezer by name (QA 2026-12-19: save_artist_image did nothing for Spotify links).
func TestArtistImageLookedUpByName(t *testing.T) {
	old := fetchArt
	defer func() { fetchArt = old }()
	var rec []string
	hooks(t, &rec)
	fetched := ""
	fetchArt = func(_ context.Context, _ *http.Client, u string) ([]byte, error) { fetched = u; return pngBytes(), nil }
	root := t.TempDir()
	file := filepath.Join(root, "Band", "Album", "01.mp3")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("x"), 0o644)
	asked := []string{}
	cfg := Config{Root: root, memo: &memo{}, Files: Files{ArtistImage: true, ArtistTemplate: "folder", LocalArtFormat: "jpg", JPEGQuality: 90},
		ArtistPicture: func(_ context.Context, name string) string { asked = append(asked, name); return map[string]string{"Band": "https://x/band.jpg"}[name] }}
	finish(context.Background(), cfg, meta.Track{Title: "t", Artist: "Band feat. Guest", Artists: []string{"Band", "Guest"}, AlbumArtist: "Band"}, file, "src", "", false)
	if _, err := os.Stat(filepath.Join(root, "Band", "folder.jpg")); err != nil || fetched != "https://x/band.jpg" || len(asked) != 1 || asked[0] != "Band" {
		t.Fatalf("asked %v fetched %q err %v", asked, fetched, err)
	}
	other := filepath.Join(root, "Nobody", "Album", "01.mp3")
	os.MkdirAll(filepath.Dir(other), 0o755)
	os.WriteFile(other, []byte("x"), 0o644)
	fetched = ""
	finish(context.Background(), cfg, meta.Track{Title: "t", Artists: []string{"Nobody"}}, other, "src", "", false)
	if fetched != "" || asked[len(asked)-1] != "Nobody" {
		t.Fatalf("no match still fetched %q (asked %v)", fetched, asked)
	}
}
