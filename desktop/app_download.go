package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/meta"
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

func (a *App) fail(kind, msg string) {
	a.send("download:error", map[string]string{"kind": kind, "message": msg})
}

// DownloadLink starts one download job for a Deezer track link; the outcome arrives as events.
func (a *App) DownloadLink(raw string) error {
	id, ok := meta.ParseDeezerTrackLink(raw)
	if !ok {
		a.fail("link", "That is not a Deezer track link. Paste a link like https://www.deezer.com/track/123.")
		return nil
	}
	lib := a.Library()
	if fi, err := os.Stat(lib); lib == "" || err != nil || !fi.IsDir() {
		a.fail("library", "Choose an existing music folder first.")
		return nil
	}
	s, err := a.acct()
	if err != nil {
		a.fail("other", err.Error())
		return nil
	}
	ctx, release, err := a.claim()
	if err != nil {
		return err
	}

	go func() {
		defer release()
		fetch := a.fetchTrack
		if fetch == nil {
			fetch = meta.FetchDeezerTrack
		}
		t, err := fetch(ctx, id)
		if ctx.Err() != nil {
			release()
			a.fail("other", "Download cancelled.")
			return
		}
		if err != nil {
			release()
			a.fail("other", "Could not read the track from Deezer: "+err.Error())
			return
		}
		var last time.Time
		var ld, lt int64
		cfg, ff := a.jobConfig()
		res, err := job.DownloadTrack(ctx, s.lane, library.New(lib), t, cfg, func(done, total int64) {
			ld, lt = done, total
			if time.Since(last) < 100*time.Millisecond && !(total > 0 && done == total) {
				return
			}
			last = time.Now()
			a.send("download:progress", map[string]int64{"done": done, "total": total})
		})
		var dl *job.ErrDailyLimit
		var ns *job.NoSourceError
		switch {
		case err == nil:
			a.send("download:progress", map[string]int64{"done": ld, "total": lt})
			release()
			a.send("download:done", map[string]any{"path": res.Path, "source": res.Source, "skipped": res.Skipped, "format": res.Format, "reasons": res.Reasons, "daily_limit": res.DailyLimit})
		case errors.As(err, &dl):
			release()
			a.send("download:error", map[string]string{"kind": "daily_limit", "reasons": strings.Join(res.Reasons, "\n"),
				"message": "You reached today's free limit. It resets at " + dl.Reset.Local().Format("15:04") + " (your local time)."})
		case errors.Is(err, job.ErrSignedOut):
			release()
			a.fail("signed_out", "You are signed out. Sign in again.")
		case errors.As(err, &ns):
			release()
			kind := "no_source"
			if ff == "" && strings.Contains(strings.Join(ns.Reasons, ";"), "needs FFmpeg") {
				kind = "no_ffmpeg"
			}
			a.send("download:error", map[string]string{"kind": kind, "reasons": strings.Join(ns.Reasons, "\n"),
				"message": "No source could provide this track: " + strings.Join(ns.Reasons, "; ")})
		case errors.Is(err, context.Canceled):
			release()
			a.fail("other", "Download cancelled.")
		default:
			release()
			a.fail("other", fmt.Sprint(err))
		}
	}()
	return nil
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
	return job.Config{Format: format.Parse(st.Format), Allow16: st.Allow16, PreferExplicit: st.PreferExplicit, Strict: st.StrictMatching, FFmpeg: ff,
		Direct: map[string]direct.Source{"youtube": direct.NewYouTube(), "jiosaavn": direct.NewJioSaavn(), "netease": direct.NewNetEase()}}, ff
}

func (a *App) CancelDownload() {
	a.dlMu.Lock()
	defer a.dlMu.Unlock()
	if a.dlCancel != nil {
		a.dlCancel()
	}
}
