package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/go-flac/flacvorbis"
	flac "github.com/go-flac/go-flac"
)

var _ job.Placer = (*Library)(nil)

var tr = meta.Track{Title: "Song", Version: "Live", Artist: "A", Artists: []string{"A", "B"}, Album: "Alb",
	AlbumArtist: "A", ISRC: "USABC1234567", ReleaseDate: "2004-01-02", Year: 2004, TrackNumber: 3, DiscNumber: 1}

func part(t *testing.T, l *Library) string {
	p, err := l.PartPath(tr)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	b, _ := os.ReadFile("testdata/tiny.flac")
	os.WriteFile(p, b, 0o644)
	return p
}

func TestPlace(t *testing.T) {
	root := t.TempDir()
	l := New(root)
	p := part(t, l)
	if want := filepath.Join(root, RelPath(tr)) + ".part"; p != want {
		t.Fatalf("%q != %q", p, want)
	}
	if _, ok := l.Exists(tr); ok {
		t.Fatal("exists before place")
	}
	final, err := l.Place(context.Background(), tr, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal(".part remains")
	}
	if g, ok := l.Exists(tr); !ok || g != final {
		t.Fatal("not exists")
	}
	f, err := flac.ParseFile(final)
	if err != nil {
		t.Fatal(err)
	}
	var vc *flacvorbis.MetaDataBlockVorbisComment
	for _, m := range f.Meta {
		if m.Type == flac.VorbisComment {
			vc, _ = flacvorbis.ParseFromMetaDataBlock(*m)
		}
	}
	if vc == nil {
		t.Fatal("no comments")
	}
	for k, want := range map[string][]string{"TITLE": {"Song"}, "VERSION": {"Live"}, "ARTIST": {"A", "B"},
		"ALBUM": {"Alb"}, "ALBUMARTIST": {"A"}, "TRACKNUMBER": {"3"}, "DISCNUMBER": {"1"},
		"DATE": {"2004-01-02"}, "ISRC": {"USABC1234567"}} {
		got, _ := vc.Get(k)
		if len(got) != len(want) || (len(got) > 0 && got[0] != want[0]) || (len(got) > 1 && got[1] != want[1]) {
			t.Errorf("%s = %v want %v", k, got, want)
		}
	}
}

func TestPlaceExistingAndBadFile(t *testing.T) {
	l := New(t.TempDir())
	p := part(t, l)
	final, _ := l.Place(context.Background(), tr, p)
	before, _ := os.ReadFile(final)
	p = part(t, l)
	if _, err := l.Place(context.Background(), tr, p); err == nil {
		t.Fatal("overwrote")
	}
	if after, _ := os.ReadFile(final); string(after) != string(before) {
		t.Fatal("final changed")
	}

	l2 := New(t.TempDir())
	p2, _ := l2.PartPath(tr)
	os.MkdirAll(filepath.Dir(p2), 0o755)
	os.WriteFile(p2, []byte("not a flac at all"), 0o644)
	if _, err := l2.Place(context.Background(), tr, p2); err == nil {
		t.Fatal("tagged non-flac")
	}
	if _, ok := l2.Exists(tr); ok {
		t.Fatal("final exists after failure")
	}
}
