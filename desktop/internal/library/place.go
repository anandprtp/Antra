package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/go-flac/flacvorbis"
	flac "github.com/go-flac/go-flac"
)

type Library struct{ root string }

func New(root string) *Library { return &Library{root: root} }

func (l *Library) final(t meta.Track) string { return filepath.Join(l.root, RelPath(t)) }

// PartPath is next to the final file, so the rename stays on one volume.
func (l *Library) PartPath(t meta.Track) (string, error) { return l.final(t) + ".part", nil }

func (l *Library) Exists(t meta.Track) (string, bool) {
	p := l.final(t)
	st, err := os.Stat(p)
	return p, err == nil && st.Mode().IsRegular()
}

// Place tags the finished .part and moves it to its final name; it never overwrites.
func (l *Library) Place(ctx context.Context, t meta.Track, partPath string) (string, error) {
	final := l.final(t)
	if _, err := os.Lstat(final); err == nil {
		return "", fmt.Errorf("library: %s already exists", final)
	}
	f, err := flac.ParseFile(partPath)
	if err != nil {
		return "", fmt.Errorf("library: not a FLAC file: %w", err)
	}
	vc := flacvorbis.New()
	add := func(k, v string) {
		if v != "" {
			vc.Add(k, v)
		}
	}
	add("TITLE", t.Title)
	add("VERSION", t.Version)
	artists := t.Artists
	if len(artists) == 0 && t.Artist != "" {
		artists = []string{t.Artist}
	}
	for _, a := range artists {
		add("ARTIST", a)
	}
	add("ALBUM", t.Album)
	add("ALBUMARTIST", t.AlbumArtist)
	if t.TrackNumber > 0 {
		add("TRACKNUMBER", strconv.Itoa(t.TrackNumber))
	}
	if t.DiscNumber > 0 {
		add("DISCNUMBER", strconv.Itoa(t.DiscNumber))
	}
	add("DATE", t.ReleaseDate)
	add("ISRC", t.ISRC)
	blk := vc.Marshal()
	kept := f.Meta[:0]
	replaced := false
	for _, m := range f.Meta {
		if m.Type == flac.VorbisComment {
			if !replaced {
				kept = append(kept, &blk)
				replaced = true
			}
			continue
		}
		kept = append(kept, m)
	}
	if !replaced {
		kept = append(kept, &blk)
	}
	f.Meta = kept
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return "", err
	}
	tmp := final + ".tag"
	if err := f.Save(tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Remove(partPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return final, err
	}
	return final, nil
}
