package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/go-flac/flacvorbis"
	flac "github.com/go-flac/go-flac"
)

// final is where t goes: the fixed C2 layout, or the organizer's target.
func (l *Library) final(t meta.Track, ext string) string {
	if !l.org {
		return filepath.Join(l.root, RelPath(t, ext))
	}
	p, ex, skip, _ := l.target(t, naming.Output{Ext: ext})
	if skip && ex != "" {
		return ex
	}
	return p
}

// wantKind maps each output extension to the body kind it must hold.
var wantKind = map[string]media.Kind{".flac": media.FLAC, ".m4a": media.MP4, ".opus": media.Ogg, ".mp3": media.MP3}

func checkExt(ext string) error {
	if _, ok := wantKind[ext]; !ok {
		return fmt.Errorf("library: unsupported extension %q", ext)
	}
	return nil
}

// PartPath is next to the final file, so the rename stays on one volume.
func (l *Library) PartPath(t meta.Track, ext string) (string, error) {
	if err := checkExt(ext); err != nil {
		return "", err
	}
	l.mu.Lock()
	f := l.final(t, ext)
	l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return "", err
	}
	return f + ".part", nil
}

func (l *Library) Exists(t meta.Track, ext string) (string, bool) {
	if checkExt(ext) != nil {
		return "", false
	}
	if l.org {
		l.mu.Lock()
		defer l.mu.Unlock()
		_, ex, skip, err := l.target(t, naming.Output{Ext: ext})
		return ex, err == nil && skip
	}
	p := l.final(t, ext)
	st, err := os.Stat(p)
	return p, err == nil && st.Mode().IsRegular()
}

// Place tags a finished FLAC .part (other formats arrive tagged by FFmpeg and are only
// checked against their extension) and moves it to its final name; it never overwrites.
func (l *Library) Place(ctx context.Context, t meta.Track, partPath, ext string) (string, error) {
	if err := checkExt(ext); err != nil {
		return "", err
	}
	if l.org { // C2 wrapper over the organizer until Task 9 tags after PlaceOut
		if ext == ".flac" {
			if err := tagFLACInPlace(t, partPath); err != nil {
				return "", err
			}
		}
		return l.PlaceOut(ctx, t, partPath, naming.Output{Ext: ext})
	}
	final := l.final(t, ext)
	if _, err := os.Lstat(final); err == nil {
		return "", fmt.Errorf("library: %s already exists", final)
	}
	if ext != ".flac" {
		return l.placeTagged(t, partPath, final, ext)
	}
	f, err := flacWithTags(t, partPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return "", err
	}
	tmpf, err := os.CreateTemp(filepath.Dir(final), ".tag-*")
	if err != nil {
		return "", err
	}
	tmp := tmpf.Name()
	tmpf.Close()
	if err := os.Chmod(tmp, 0o644); err != nil { // CreateTemp is 0600; media servers run as other users
		os.Remove(tmp)
		return "", err
	}
	defer os.Remove(tmp)
	if err := f.Save(tmp); err != nil {
		return "", err
	}
	if err := syncPath(tmp); err != nil { // data must be on disk before the .part is deleted
		return "", err
	}
	if err := publish(tmp, final); err != nil {
		return "", err
	}
	if err := os.Remove(partPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return final, err
	}
	return final, nil
}

// flacWithTags parses a FLAC file and replaces its Vorbis comment with t's tags (C2).
func flacWithTags(t meta.Track, path string) (*flac.File, error) {
	f, err := flac.ParseFile(path)
	if err != nil {
		return nil, fmt.Errorf("library: not a FLAC file: %w", err)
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
	date := t.ReleaseDate
	if date == "" && t.Year > 0 {
		date = strconv.Itoa(t.Year)
	}
	add("DATE", date)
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
	return f, nil
}

// tagFLACInPlace rewrites a .part with t's tags through a temp file and a rename.
func tagFLACInPlace(t meta.Track, part string) error {
	f, err := flacWithTags(t, part)
	if err != nil {
		return err
	}
	tmp := part + ".tag"
	if err := f.Save(tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := renameFile(tmp, part); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (l *Library) placeTagged(t meta.Track, partPath, final, ext string) (string, error) {
	in, err := os.Open(partPath)
	if err != nil {
		return "", err
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(in, head)
	in.Close()
	if k := media.Sniff(head[:n]); k != wantKind[ext] {
		return "", fmt.Errorf("library: body is %s, not %s", k, ext)
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return "", err
	}
	if err := syncPath(partPath); err != nil {
		return "", err
	}
	if err := publish(partPath, final); err != nil {
		return "", err
	}
	if err := os.Remove(partPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return final, err
	}
	return final, nil
}

// syncPath fsyncs a file; a var so a test can watch the order.
var syncPath = func(p string) error {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Tidy removes the album and artist folders of t when empty (os.Remove only; never the root).
func (l *Library) Tidy(t meta.Track) {
	// .flac only names the folder, which is the same for every extension
	l.mu.Lock()
	f := l.final(t, ".flac")
	l.mu.Unlock()
	for d := filepath.Dir(f); d != l.root && strings.HasPrefix(d, l.root); d = filepath.Dir(d) {
		if os.Remove(d) != nil {
			return
		}
	}
}

var errExists = errors.New("library: file already exists")

// publish makes final appear with tmp's content, failing if final exists (never overwrites).
func publish(tmp, final string) error {
	err := os.Link(tmp, final)
	if err == nil {
		return nil
	}
	if _, serr := os.Lstat(final); serr == nil {
		return fmt.Errorf("%w: %s", errExists, final)
	}
	// no hard links here (FAT, other volume): exclusive create, copy, fsync
	out, err := os.OpenFile(final, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%w: %s", errExists, final)
		}
		return err
	}
	in, err := os.Open(tmp)
	if err == nil {
		_, err = io.Copy(out, in)
		in.Close()
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(final)
	}
	return err
}
