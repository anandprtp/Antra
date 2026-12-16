package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/anandprtp/Antra/desktop/internal/locallib"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// onFileDrop receives the paths of files dropped on the window (Task 3 sets it). Nil-safe.
var onFileDrop func([]string)

// registerFileDrop is called from OnStartup.
func registerFileDrop(ctx context.Context) {
	wruntime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		if f := onFileDrop; f != nil && len(paths) > 0 {
			f(paths)
		}
	})
}

// Lyrics are the lyrics embedded in a local file.
type Lyrics struct {
	Synced []LyricLine `json:"synced"`
	Plain  string      `json:"plain"`
}

// LyricLine is one timed line.
type LyricLine struct {
	Ms   int    `json:"ms"`
	Text string `json:"text"`
}

func (a *App) localRoot() string { return a.Settings().Library }

// LocalLibrary lists the albums and playlists in the music folder.
func (a *App) LocalLibrary() []locallib.Release {
	rs, err := locallib.Scan(a.localRoot(), a.Settings().prefs())
	if err != nil {
		return []locallib.Release{}
	}
	return rs
}

// LocalRelease lists one release's tracks.
func (a *App) LocalRelease(id string) []locallib.LocalTrack {
	ts, err := locallib.Tracks(a.localRoot(), id)
	if err != nil {
		return []locallib.LocalTrack{}
	}
	return ts
}

// LocalLyrics returns the lyrics embedded in a track, or empty ones.
func (a *App) LocalLyrics(trackID string) Lyrics {
	out := Lyrics{Synced: []LyricLine{}}
	synced, plain, err := locallib.Default().Lyrics(a.localRoot(), trackID)
	if err != nil {
		return out
	}
	for _, l := range synced {
		out.Synced = append(out.Synced, LyricLine{l.Ms, l.Text})
	}
	out.Plain = plain
	return out
}

// LocalShowInFolder opens the file manager on a release or track.
func (a *App) LocalShowInFolder(id string) error {
	p, err := locallib.Default().Path(a.localRoot(), id)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", "/select,"+p)
	case "darwin":
		cmd = exec.Command("open", "-R", p)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(p))
	}
	return cmd.Start()
}
