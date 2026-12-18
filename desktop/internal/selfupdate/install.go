package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Kind is how an install replaces itself.
type Kind string

const (
	KindExe      Kind = "exe"      // Windows: Antra.exe (from the zip); ffmpeg/fpcalc beside it stay as they are
	KindApp      Kind = "app"      // macOS: the whole Antra.app bundle, swapped as a directory
	KindAppImage Kind = "appimage" // Linux: the AppImage file ($APPIMAGE)
	KindFlatpak  Kind = "flatpak"  // Flathub updates it; the app never touches it
	KindManual   Kind = "manual"   // a plain binary or anything else: the user downloads the release
)

// Install says what to replace for the running program exe (os.Executable, symlinks resolved) on goos.
// appimage is $APPIMAGE; flatpak is true inside a Flatpak sandbox. relaunch is what to start after the swap.
func Install(goos, exe, appimage string, flatpak bool) (target, relaunch string, k Kind) {
	if flatpak {
		return "", "", KindFlatpak
	}
	switch goos {
	case "windows":
		if strings.EqualFold(filepath.Ext(exe), ".exe") {
			return exe, exe, KindExe
		}
	case "darwin":
		macos := filepath.Dir(exe)
		contents := filepath.Dir(macos)
		bundle := filepath.Dir(contents)
		if filepath.Base(macos) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(bundle, ".app") {
			return bundle, exe, KindApp
		}
	case "linux":
		if strings.HasPrefix(appimage, "/") && strings.HasSuffix(appimage, ".AppImage") {
			return appimage, appimage, KindAppImage
		}
	}
	return "", "", KindManual
}

// Writable reports whether files can be created beside target (a portable copy in Program Files cannot).
func Writable(target string) bool {
	f, err := os.CreateTemp(filepath.Dir(target), ".antra-update-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	return os.Remove(name) == nil
}

// Stage turns a verified download (part, beside target) into what goes in target's place: the executable
// file itself, or for KindApp the bundle unpacked from part into target+".new". part is consumed.
func Stage(k Kind, part, target string) (string, error) {
	switch k {
	case KindExe, KindAppImage:
		if err := os.Chmod(part, 0o755); err != nil {
			os.Remove(part)
			return "", fmt.Errorf("%w: %v", ErrCannotSwap, err)
		}
		return part, nil
	case KindApp:
		dir := target + ".new"
		os.RemoveAll(dir)
		defer os.Remove(part)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("%w: %v", ErrCannotSwap, err)
		}
		app, err := unpackApp(part, dir)
		if err != nil {
			os.RemoveAll(dir)
			return "", err
		}
		return app, nil
	}
	os.Remove(part)
	return "", ErrCannotSwap
}

// Swap moves the current copy to target+".old" and next into target. Windows allows renaming a running exe,
// which is what lets the running app replace itself. If the second rename fails the current copy goes back.
func Swap(target, next string) error {
	old := target + ".old"
	if err := os.RemoveAll(old); err != nil {
		return fmt.Errorf("%w: %v", ErrCannotSwap, err)
	}
	if err := os.Rename(target, old); err != nil {
		return fmt.Errorf("%w: %v", ErrCannotSwap, err)
	}
	if err := os.Rename(next, target); err != nil {
		if back := os.Rename(old, target); back != nil {
			return errors.Join(ErrCannotSwap, err, back)
		}
		return fmt.Errorf("%w: %v", ErrCannotSwap, err)
	}
	if strings.HasSuffix(filepath.Dir(next), ".new") {
		os.RemoveAll(filepath.Dir(next)) // the emptied staging dir of an app bundle
	}
	return nil
}

// Restore puts target+".old" back in place; the copy that failed is removed (or left as target+".bad" when the
// OS still holds it, for Cleanup).
func Restore(target string) error {
	old, bad := target+".old", target+".bad"
	if _, err := os.Lstat(old); err != nil {
		return fmt.Errorf("%w: no previous copy: %v", ErrCannotSwap, err)
	}
	_ = os.RemoveAll(bad)
	if aside := os.Rename(target, bad); aside != nil && !errors.Is(aside, os.ErrNotExist) {
		return fmt.Errorf("%w: %v", ErrCannotSwap, aside)
	}
	if back := os.Rename(old, target); back != nil {
		return fmt.Errorf("%w: %v", ErrCannotSwap, back)
	}
	_ = os.RemoveAll(bad) // fails while Windows still holds it; Cleanup takes it later
	return nil
}

// Cleanup removes what an update left beside target; a file still in use is left for the next launch.
func Cleanup(target string) {
	if target == "" {
		return
	}
	for _, s := range []string{".old", ".bad", ".part", ".new"} {
		os.RemoveAll(target + s)
	}
}

// MarkerEnv names, for the relaunched copy, the file it writes in the temp folder once it is up. The old copy
// waits for that file before it quits; without it the swap is undone.
const MarkerEnv = "ANTRA_UPDATE_STARTED"

var markerRe = regexp.MustCompile(`^antra-update-[0-9a-f]{16}\.ok$`)

// NewMarker is a fresh marker path in dir.
func NewMarker(dir string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return filepath.Join(dir, "antra-update-"+hex.EncodeToString(b)+".ok")
}

// Started writes the marker when this process was started by an update; only a well-formed name, only in dir.
func Started(dir string) bool {
	name := os.Getenv(MarkerEnv)
	os.Unsetenv(MarkerEnv)
	if !markerRe.MatchString(name) {
		return false
	}
	return os.WriteFile(filepath.Join(dir, name), []byte("ok\n"), 0o600) == nil
}

// Relaunch starts exe with the marker named in its environment and waits up to wait for the marker.
// true: the new copy runs (the caller quits). false: it did not start in time or exited first; it is stopped.
func Relaunch(exe, marker string, wait time.Duration) bool {
	os.Remove(marker)
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), MarkerEnv+"="+filepath.Base(marker))
	if err := cmd.Start(); err != nil {
		return false
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	up := func() bool {
		if _, err := os.Stat(marker); err == nil {
			os.Remove(marker)
			return true
		}
		return false
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	limit := time.NewTimer(wait)
	defer limit.Stop()
	for {
		select {
		case <-tick.C:
			if up() {
				return true
			}
		case <-done:
			return up() // it may have written the marker and then quit by itself
		case <-limit.C:
			if up() {
				return true
			}
			_ = cmd.Process.Kill()
			<-done
			return false
		}
	}
}

// unpackApp extracts a .app.tar.gz holding exactly one "<name>.app/" tree of plain files and directories into dir.
// Links, devices, absolute or ".." names and a second top-level entry are refused.
func unpackApp(archive, dir string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrCannotSwap, err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return "", ErrManifest
	}
	tr := tar.NewReader(zr)
	top := ""
	var written int64
	for h, err := tr.Next(); err != io.EOF; h, err = tr.Next() {
		if err != nil {
			return "", ErrManifest
		}
		name, head, ok := appEntry(h.Name, top)
		if !ok {
			return "", ErrManifest
		}
		if name == "" {
			continue
		}
		top = head
		dst := filepath.Join(dir, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return "", fmt.Errorf("%w: %v", ErrCannotSwap, err)
			}
		case tar.TypeReg:
			if written += h.Size; written > 3*MaxAsset {
				return "", ErrSize
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return "", fmt.Errorf("%w: %v", ErrCannotSwap, err)
			}
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(h.Mode)&0o755|0o600)
			if err != nil {
				return "", fmt.Errorf("%w: %v", ErrCannotSwap, err)
			}
			_, err = io.Copy(out, io.LimitReader(tr, h.Size))
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return "", fmt.Errorf("%w: %v", ErrCannotSwap, err)
			}
		default:
			return "", ErrManifest
		}
	}
	if top == "" {
		return "", ErrManifest
	}
	return filepath.Join(dir, top), nil
}

// appEntry checks one archive name: relative, slash-separated, no "..", under a single "<name>.app" top folder
// (top, once known). name "" with ok: the archive root itself, skipped.
func appEntry(raw, top string) (name, head string, ok bool) {
	name = strings.TrimPrefix(raw, "./")
	if name == "" || name == "." {
		return "", top, true
	}
	if strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || slices.Contains(strings.Split(name, "/"), "..") {
		return "", "", false
	}
	head, _, _ = strings.Cut(name, "/")
	if !strings.HasSuffix(head, ".app") || (top != "" && head != top) {
		return "", "", false
	}
	return name, head, true
}
