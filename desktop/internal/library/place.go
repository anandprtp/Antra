package library

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

// final is where t goes in the organizer (the existing file when it is a skip).
func (l *Library) final(t meta.Track, ext string) string {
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

var linkFile = os.Link

var errExists = errors.New("library: file already exists")

// publish makes final appear with tmp's content, failing if final exists (never overwrites).
func publish(tmp, final string) error {
	err := linkFile(tmp, final)
	if err == nil {
		return nil
	}
	if _, serr := os.Lstat(final); serr == nil {
		return fmt.Errorf("%w: %s", errExists, final)
	}
	// no hard links here (FAT, other volume): copy to a sibling temp, fsync,
	// then rename, so a kill mid-copy never leaves a short file at final
	out, err := os.CreateTemp(filepath.Dir(final), ".antra-pub-*.tmp")
	if err != nil {
		return err
	}
	temp := out.Name()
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
	if err == nil {
		if _, serr := os.Lstat(final); serr == nil { // rename would replace it
			err = fmt.Errorf("%w: %s", errExists, final)
		} else {
			err = renameFile(temp, final)
		}
	}
	if err != nil {
		os.Remove(temp)
	}
	return err
}
