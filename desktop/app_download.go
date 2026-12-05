package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/job"
)

// Settings is what the user chose; the zero value of a key missing from settings.json means its default.
type Settings struct {
	Library        string `json:"library"`
	Format         string `json:"format"`
	PreferExplicit bool   `json:"prefer_explicit"`
	StrictMatching bool   `json:"strict_matching"`
	Allow16        bool   `json:"allow_16bit_fallback"`
}

func defaultSettings() Settings {
	return Settings{Format: string(format.FLAC), PreferExplicit: true, Allow16: true}
}

func (a *App) settingsPath() (string, error) {
	s, err := a.acct()
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dir, "settings.json"), nil
}

// Settings reads settings.json over the defaults, so an old file with only "library" still works.
func (a *App) Settings() Settings {
	s := defaultSettings()
	if p, err := a.settingsPath(); err == nil {
		if b, err := os.ReadFile(p); err == nil {
			if err := json.Unmarshal(b, &s); err != nil {
				log.Printf("settings.json unreadable, using defaults: %v", err)
				s = defaultSettings()
			}
		}
	}
	s.Format = string(format.Parse(s.Format))
	return s
}

// SetSettings stores everything; the library must be empty or an existing folder.
func (a *App) SetSettings(s Settings) error {
	if s.Library == "" { // empty means keep; only SetLibrary changes the folder
		s.Library = a.Settings().Library
	}
	if s.Library != "" {
		if !filepath.IsAbs(s.Library) {
			return errors.New("choose a full folder path")
		}
		s.Library = filepath.Clean(s.Library)
		if fi, err := os.Stat(s.Library); err != nil || !fi.IsDir() {
			return errors.New("that folder does not exist")
		}
	}
	s.Format = string(format.Parse(s.Format))
	p, err := a.settingsPath()
	if err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// FFmpegFound says whether conversions to other formats can run.
func (a *App) FFmpegFound() bool {
	_, err := ffmpeg.Find()
	return err == nil
}

// Library is the chosen music folder, or "" when none is set.
func (a *App) Library() string { return a.Settings().Library }

func (a *App) SetLibrary(path string) error {
	s := a.Settings()
	s.Library = path
	if path == "" {
		return errors.New("choose a full folder path")
	}
	return a.SetSettings(s)
}

// PickLibrary opens the folder dialog; "" means cancelled.
func (a *App) PickLibrary() string {
	dir, err := runtime.OpenDirectoryDialog(a.context(), runtime.OpenDialogOptions{Title: "Choose your music folder"})
	if err != nil {
		return ""
	}
	return dir
}

func (a *App) send(name string, data any) {
	if a.emit != nil {
		a.emit(name, data)
	} else if a.ctx != nil {
		runtime.EventsEmit(a.ctx, name, data)
	}
}

// claim takes the one job slot; release frees it (once) and is called before the final event
// so a new job right after it is not refused.
func (a *App) claim() (context.Context, func(), error) {
	a.dlMu.Lock()
	defer a.dlMu.Unlock()
	if a.dlCancel != nil {
		return nil, nil, errors.New("a download is already running")
	}
	ctx, cancel := context.WithCancel(a.context())
	a.dlCancel = cancel
	var once sync.Once
	return ctx, func() {
		once.Do(func() {
			cancel()
			a.dlMu.Lock()
			a.dlCancel = nil
			a.dlMu.Unlock()
		})
	}, nil
}

// jobConfig builds the job settings; ff is "" when FFmpeg is missing (steps that need it say so).
func (a *App) jobConfig() (job.Config, string) {
	ff, _ := ffmpeg.Find()
	st := a.Settings()
	src := a.directSrc
	if src == nil {
		src = map[string]direct.Source{"youtube": direct.NewYouTube(), "jiosaavn": direct.NewJioSaavn(), "netease": direct.NewNetEase()}
	}
	return job.Config{Format: format.Parse(st.Format), Allow16: st.Allow16, PreferExplicit: st.PreferExplicit, Strict: st.StrictMatching, FFmpeg: ff,
		Direct: src}, ff
}

func (a *App) CancelDownload() {
	a.dlMu.Lock()
	defer a.dlMu.Unlock()
	if a.dlCancel != nil {
		a.dlCancel()
	}
}
