package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/match"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/postcmd"
	"github.com/anandprtp/Antra/desktop/internal/tag"
	"github.com/anandprtp/Antra/desktop/internal/verify"
)

// Settings is what the user chose. JSON keys are the Python names (Settings table of the
// C5 plan), so C7's config import maps 1:1. A missing key means its default; an unknown or
// malformed value means its default too, never a failure.
type Settings struct {
	Library        string `json:"library"`
	Format         string `json:"format"`
	PreferExplicit bool   `json:"prefer_explicit"`
	StrictMatching bool   `json:"strict_matching"`
	Allow16        bool   `json:"allow_16bit_fallback"`

	FolderStructureTemplate     string `json:"folder_structure_template"`
	AlbumTrackFilenameTemplate  string `json:"album_track_filename_template"`
	SingleTrackFilenameTemplate string `json:"single_track_filename_template"`
	SingleTrackStructure        string `json:"single_track_structure"`
	MultiDiscHandling           string `json:"multi_disc_handling"`
	TrackNumberPadding          int    `json:"track_number_padding"`
	IllegalCharacterReplacement string `json:"illegal_character_replacement"`
	WhitespaceHandling          string `json:"whitespace_handling"`
	TitleCasing                 string `json:"title_casing"`
	ArtistCasing                string `json:"artist_casing"`
	FeaturedArtistsMode         string `json:"featured_artists_mode"`
	RemoveAlbumVersion          bool   `json:"remove_album_version"`
	RemoveDuplicateArtists      bool   `json:"remove_duplicate_artists"`
	MultiArtistSeparator        string `json:"multi_artist_separator"`
	AlbumVariousArtists         bool   `json:"album_various_artists"`
	FilenameConflictBehavior    string `json:"filename_conflict_behavior"`

	LibraryMode          string `json:"library_mode"`
	PlaylistStorageMode  string `json:"playlist_storage_mode"`
	PlaylistRenumber     bool   `json:"playlist_renumber"`
	PlaylistPruneOrphans string `json:"playlist_prune_orphans"`

	DisabledTags        []string `json:"disabled_tags"`
	WriteAntraTags      bool     `json:"write_antra_tags"`
	DateFormat          string   `json:"date_format"`
	WriteID3v1          bool     `json:"write_id3v1"`
	EmbeddedArtworkSize int      `json:"embedded_artwork_size"`
	EmbeddedArtworkPNG  bool     `json:"embedded_artwork_png"`
	JPEGImageQuality    int      `json:"jpeg_image_quality"`
	SaveCoverArtSidecar bool     `json:"save_cover_art_sidecar"`
	LocalArtworkSize    int      `json:"local_artwork_size"`
	LocalArtworkFormat  string   `json:"local_artwork_format"`
	CoverImageTemplate  string   `json:"cover_image_template"`
	SaveArtistImage     bool     `json:"save_artist_image"`
	ArtistImageTemplate string   `json:"artist_image_template"`

	FetchLyrics          bool    `json:"fetch_lyrics"`
	ReplayGain           bool    `json:"replaygain"`
	VerifyAudio          bool    `json:"verify_audio"`
	VerifyAudioThreshold float64 `json:"verify_audio_threshold"`
	SidecarCUE           bool    `json:"sidecar_cue"`
	SidecarNFO           bool    `json:"sidecar_nfo"`
	SidecarJSON          bool    `json:"sidecar_json"`

	PostCommandEnabled   bool   `json:"post_command_enabled"`
	PostCommandConfirmed bool   `json:"post_command_confirmed"`
	PostCommand          string `json:"post_command"`
	PostCommandMode      string `json:"post_command_mode"`
	PostCommandTimeout   int    `json:"post_command_timeout"`

	DisabledSources []string `json:"disabled_sources"` // ladder steps to skip (C7-R13)
	SourceMode      string   `json:"source_mode"`      // "auto": the format's ladder; "custom": only source_order, in order
	SourceOrder     []string `json:"source_order"`     // custom mode's sources, first tried first
	AutoSyncEnabled bool     `json:"auto_sync_enabled"`
	AutoSyncHour    int      `json:"auto_sync_hour"`
	AutoSyncMinute  int      `json:"auto_sync_minute"`
	AutoSyncDays    int      `json:"auto_sync_days"` // bitmask, Mon = bit 0 ... Sun = bit 6 (C7-R7)
	AppleStorefront string   `json:"apple_storefront"`
	CheckUpdates    bool     `json:"check_updates"` // in-app updates: check at start and every few hours
}

// ladderSources are the ids disabled_sources may name.
var ladderSources = []string{"deezer", "tidal", "amazon", "qobuz", "apple", "youtube", "jiosaavn", "netease", "netease_flac"}

func defaultSettings() Settings {
	d := naming.Defaults()
	return Settings{Format: string(format.FLAC), PreferExplicit: true, Allow16: true,
		FolderStructureTemplate: d.FolderStructureTemplate, AlbumTrackFilenameTemplate: d.AlbumTrackFilenameTemplate,
		SingleTrackFilenameTemplate: d.SingleTrackFilenameTemplate, SingleTrackStructure: d.SingleTrackStructure,
		MultiDiscHandling: d.MultiDiscHandling, TrackNumberPadding: d.TrackNumberPadding,
		IllegalCharacterReplacement: d.IllegalCharacterReplacement, WhitespaceHandling: d.WhitespaceHandling,
		TitleCasing: d.TitleCasing, ArtistCasing: d.ArtistCasing, FeaturedArtistsMode: d.FeaturedArtistsMode,
		RemoveAlbumVersion: d.RemoveAlbumVersion, RemoveDuplicateArtists: d.RemoveDuplicateArtists,
		MultiArtistSeparator: d.MultiArtistSeparator, AlbumVariousArtists: d.AlbumVariousArtists,
		FilenameConflictBehavior: d.FilenameConflictBehavior,
		LibraryMode:              "smart_dedup", PlaylistStorageMode: "playlist_folder", PlaylistRenumber: true, PlaylistPruneOrphans: "ask",
		DisabledTags: []string{}, WriteAntraTags: true, DateFormat: "iso", WriteID3v1: true, EmbeddedArtworkSize: 1000,
		JPEGImageQuality: 90, LocalArtworkFormat: "jpg", CoverImageTemplate: "cover", ArtistImageTemplate: "folder",
		FetchLyrics: true, VerifyAudio: true, VerifyAudioThreshold: verify.DefaultThreshold,
		PostCommandMode: "track", PostCommandTimeout: 30,
		DisabledSources: []string{}, SourceMode: "auto", SourceOrder: []string{}, AutoSyncHour: 3, AutoSyncDays: 127, AppleStorefront: "us", CheckUpdates: true}
}

// UnmarshalJSON starts from the defaults: a missing key keeps its default, a wrongly typed
// value keeps its default (json carries on past it), only broken JSON is an error.
func (s *Settings) UnmarshalJSON(b []byte) error {
	type plain Settings
	q := plain(defaultSettings())
	var te *json.UnmarshalTypeError
	if err := json.Unmarshal(b, &q); err != nil && !errors.As(err, &te) {
		return err
	}
	*s = Settings(q)
	s.normalize()
	return nil
}

func oneOf(v, def string, ok ...string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, o := range ok {
		if v == o {
			return v
		}
	}
	return def
}

// prefs is the naming part of the settings, normalized.
func (s Settings) prefs() naming.Prefs {
	b, _ := json.Marshal(s)
	p := naming.Defaults()
	json.Unmarshal(b, &p) // the keys are the same
	return naming.Normalize(p)
}

// normalize turns every unknown or out-of-range value into its default.
func (s *Settings) normalize() {
	d := defaultSettings()
	s.Format = string(format.Parse(s.Format))
	if p, err := json.Marshal(s.prefs()); err == nil { // write the normalized naming values back
		type plain Settings // not Settings: its UnmarshalJSON would reset the other keys
		json.Unmarshal(p, (*plain)(s))
	}
	s.LibraryMode = oneOf(s.LibraryMode, d.LibraryMode, "smart_dedup", "full_albums")
	s.PlaylistStorageMode = oneOf(s.PlaylistStorageMode, d.PlaylistStorageMode, "playlist_folder", "library")
	s.PlaylistPruneOrphans = oneOf(s.PlaylistPruneOrphans, d.PlaylistPruneOrphans, "ask", "auto", "off")
	s.DateFormat = oneOf(s.DateFormat, d.DateFormat, "iso", "year", "dmy", "mdy")
	s.LocalArtworkFormat = oneOf(s.LocalArtworkFormat, d.LocalArtworkFormat, "jpg", "png", "both")
	s.PostCommandMode = oneOf(s.PostCommandMode, d.PostCommandMode, "track", "batch")
	known := map[string]bool{}
	for _, id := range tag.Toggles {
		known[id] = true
	}
	tags := []string{}
	for _, id := range s.DisabledTags {
		if id = strings.ToLower(strings.TrimSpace(id)); known[id] && !slices.Contains(tags, id) {
			tags = append(tags, id)
		}
	}
	s.DisabledTags = tags
	srcs := []string{}
	for _, id := range s.DisabledSources {
		if id = strings.ToLower(strings.TrimSpace(id)); slices.Contains(ladderSources, id) && !slices.Contains(srcs, id) {
			srcs = append(srcs, id)
		}
	}
	s.DisabledSources = srcs
	s.normalizeSources()
	s.AutoSyncHour = min(max(s.AutoSyncHour, 0), 23)
	s.AutoSyncMinute = min(max(s.AutoSyncMinute, 0), 59)
	s.AutoSyncDays = min(max(s.AutoSyncDays, 0), 127)
	if sf := strings.ToLower(strings.TrimSpace(s.AppleStorefront)); len(sf) == 2 && sf[0] >= 'a' && sf[0] <= 'z' && sf[1] >= 'a' && sf[1] <= 'z' {
		s.AppleStorefront = sf
	} else {
		s.AppleStorefront = d.AppleStorefront
	}
	if s.EmbeddedArtworkSize < 0 {
		s.EmbeddedArtworkSize = d.EmbeddedArtworkSize
	}
	if s.LocalArtworkSize < 0 {
		s.LocalArtworkSize = d.LocalArtworkSize
	}
	if s.JPEGImageQuality < 50 || s.JPEGImageQuality > 100 {
		s.JPEGImageQuality = d.JPEGImageQuality
	}
	if s.PostCommandTimeout < 1 || s.PostCommandTimeout > 600 {
		s.PostCommandTimeout = d.PostCommandTimeout
	}
	s.VerifyAudioThreshold = min(max(s.VerifyAudioThreshold, 0.20), 0.45)
	if strings.TrimSpace(s.CoverImageTemplate) == "" {
		s.CoverImageTemplate = d.CoverImageTemplate
	}
	if strings.TrimSpace(s.ArtistImageTemplate) == "" {
		s.ArtistImageTemplate = d.ArtistImageTemplate
	}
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
	s.normalize()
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
	s.normalize()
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

// testEvent feeds the test rig only: the UI polls DownloadStatus, so production emits no download:* events.
func (a *App) testEvent(name string, data any) {
	if a.emit != nil {
		a.emit(name, data)
	}
}

func (a *App) send(name string, data any) {
	if a.emit != nil {
		a.emit(name, data)
	} else if a.ctx != nil {
		runtime.EventsEmit(a.ctx, name, data)
	}
}

// claim takes the one job slot under parent (the queue's job context); release frees it (once)
// and is called before the final event.
func (a *App) claim(parent context.Context) (context.Context, func(), error) {
	a.dlMu.Lock()
	defer a.dlMu.Unlock()
	if a.dlCancel != nil {
		return nil, nil, errors.New("a download is already running")
	}
	ctx, cancel := context.WithCancel(parent)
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
func (a *App) jobConfig() (job.Config, string) { return a.jobConfigFor(a.Settings()) }

// jobConfigFor builds the job settings from st, the same Settings value the library options come from.
func (a *App) jobConfigFor(st Settings) (job.Config, string) {
	ff, _ := ffmpeg.Find()
	src := a.directSrc
	if src == nil {
		src = map[string]direct.Source{"youtube": direct.NewYouTube(), "jiosaavn": direct.NewJioSaavn(), "netease": direct.NewNetEase()}
	}
	disabled := map[string]bool{}
	for _, id := range st.DisabledTags {
		disabled[id] = true
	}
	files := job.Files{Naming: st.prefs(), Tags: tag.Options{Disabled: disabled, DateFormat: st.DateFormat, ID3v1: st.WriteID3v1},
		Provenance: st.WriteAntraTags, Version: a.Version(), EmbedSize: st.EmbeddedArtworkSize, EmbedPNG: st.EmbeddedArtworkPNG,
		JPEGQuality: st.JPEGImageQuality, CoverFile: st.SaveCoverArtSidecar, LocalArtSize: st.LocalArtworkSize,
		LocalArtFormat: st.LocalArtworkFormat, CoverTemplate: st.CoverImageTemplate, ArtistImage: st.SaveArtistImage, ArtistTemplate: st.ArtistImageTemplate, Lyrics: st.FetchLyrics,
		ReplayGain: st.ReplayGain, Verify: st.VerifyAudio, VerifyThreshold: st.VerifyAudioThreshold,
		CUE: st.SidecarCUE, NFO: st.SidecarNFO, JSON: st.SidecarJSON, PlaylistMode: st.PlaylistStorageMode,
		Prune: st.PlaylistPruneOrphans,
		Post: postcmd.Config{Enabled: st.PostCommandEnabled, Confirmed: st.PostCommandConfirmed, Template: st.PostCommand,
			Mode: st.PostCommandMode, Timeout: time.Duration(st.PostCommandTimeout) * time.Second}}
	cfg := job.Config{Format: format.Parse(st.Format), Allow16: st.Allow16, PreferExplicit: st.PreferExplicit, Strict: st.StrictMatching, FFmpeg: ff, DisabledSources: st.DisabledSources, SourceOrder: st.customOrder(),
		Direct: src, Files: files, Root: st.Library, HTTP: meta.Client()}
	if st.FetchLyrics {
		cfg.Lyrics = a.lyricsFetcher()
	}
	dz := a.deezer()
	cfg.Enrich = func(ctx context.Context, t *meta.Track) bool { // Deezer first, then iTunes, as the old enricher
		d := dz.FillAlbumFacts(ctx, t)
		return meta.FillFromITunes(ctx, nil, t) || d
	}
	if st.SaveArtistImage {
		var mu sync.Mutex
		seen := map[string]string{} // one lookup per artist per job, misses included
		cfg.ArtistPicture = func(ctx context.Context, name string) string {
			key := strings.ToLower(name)
			mu.Lock()
			u, ok := seen[key]
			mu.Unlock()
			if ok {
				return u
			}
			u, err := meta.DeezerArtistPicture(ctx, cfg.HTTP, name, match.SameName)
			if err == nil || ctx.Err() == nil {
				mu.Lock()
				seen[key] = u
				mu.Unlock()
			}
			return u
		}
	}
	return cfg, ff
}

// libraryOptions are the organizer settings.
func (a *App) libraryOptions(st Settings) library.Options {
	return library.Options{Root: st.Library, Naming: st.prefs(), Conflict: st.FilenameConflictBehavior, LibraryMode: st.LibraryMode,
		PlaylistMode: st.PlaylistStorageMode, Renumber: st.PlaylistRenumber, Prune: st.PlaylistPruneOrphans}
}

// lyricsFetcher is the provider chain with the gateway's Apple/Deezer lyrics and the cache in
// the app data dir; a.lyr replaces it in tests.
func (a *App) lyricsFetcher() *lyrics.Fetcher {
	if a.lyr != nil {
		return a.lyr
	}
	s, err := a.acct()
	if err != nil {
		return &lyrics.Fetcher{}
	}
	return &lyrics.Fetcher{Gateway: s.lane.Lyrics, Cache: lyrics.OpenCache(filepath.Join(s.dir, "lyrics_cache.json")), HTTP: meta.Client()}
}
