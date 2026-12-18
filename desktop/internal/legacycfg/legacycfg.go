// Package legacycfg reads the old Python-era Antra app's files (config.json, history.json) and
// turns them into free-app values. It never writes, and never returns a credential other than
// the three the free app keeps. Anything not in the key map is dropped (C7-R12, C7-R13).
package legacycfg

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/format"
)

// maxFile bounds what is read, so a hostile file cannot exhaust memory.
const maxFile = 32 << 20

// Dir is where the old app kept its files.
func Dir(goos string, getenv func(string) string) string {
	switch goos {
	case "windows":
		if b := getenv("LOCALAPPDATA"); b != "" {
			return filepath.Join(b, "Antra")
		}
	case "darwin":
		if h := getenv("HOME"); h != "" {
			return filepath.Join(h, "Library", "Application Support", "Antra")
		}
	default:
		if h := getenv("HOME"); h != "" {
			return filepath.Join(h, ".local", "share", "Antra")
		}
	}
	return ""
}

// AppPrefs are the look-and-feel values the frontend keeps in localStorage.
type AppPrefs struct {
	Theme         string `json:"theme"`
	Mode          string `json:"mode"`
	Font          string `json:"font"`
	CustomBase    string `json:"custom_base"`
	CustomAccent  string `json:"custom_accent"`
	NotifySound   string `json:"notify_sound"`
	NotifyVolume  *int   `json:"notify_volume"`
	PreviewVolume *int   `json:"preview_volume"`
}

// Tracked is a playlist the old app auto-synced (same JSON names as autosync.Tracked, tracked.json).
type Tracked struct {
	URL          string   `json:"url"`
	Name         string   `json:"name"`
	LastTrackIDs []string `json:"last_track_ids"`
	LastSyncTS   int64    `json:"last_sync_ts"`
	SyncEnabled  bool     `json:"sync_enabled"`
}

// Entry is one old history item (same JSON names as history.Entry, history.json).
type Entry struct {
	Date    string         `json:"date"`
	Link    string         `json:"url"`
	Title   string         `json:"title,omitempty"`
	ArtURL  string         `json:"artwork_url,omitempty"`
	Total   int            `json:"total"`
	Done    int            `json:"downloaded"`
	Failed  int            `json:"failed"`
	Skipped int            `json:"skipped"`
	Error   string         `json:"error,omitempty"`
	Sources map[string]int `json:"sources"`
	Origin  string         `json:"origin,omitempty"`
}

// Old is everything importable.
type Old struct {
	Settings                            map[string]any // free-app JSON keys only
	AppPrefs                            AppPrefs
	Tracked                             []Tracked
	History                             []Entry
	SpDC, AppleUserToken, AppleDevToken string
	HasConfig, HasHistory               bool
}

// same lists keys copied unchanged because the free Settings has the same name.
var same = []string{
	"prefer_explicit", "strict_matching", "library_mode", "playlist_storage_mode", "playlist_renumber", "playlist_prune_orphans",
	"single_track_structure", "single_track_filename_template", "album_track_filename_template", "multi_disc_handling",
	"track_number_padding", "illegal_character_replacement", "whitespace_handling", "title_casing", "artist_casing",
	"featured_artists_mode", "remove_album_version", "remove_duplicate_artists", "multi_artist_separator", "album_various_artists",
	"filename_conflict_behavior", "disabled_tags", "write_antra_tags", "date_format", "write_id3v1", "embedded_artwork_size",
	"embedded_artwork_png", "jpeg_image_quality", "save_cover_art_sidecar", "local_artwork_size", "local_artwork_format",
	"cover_image_template", "save_artist_image", "artist_image_template", "fetch_lyrics", "verify_audio_threshold",
	"sidecar_cue", "sidecar_nfo", "sidecar_json", "post_command_mode", "post_command_timeout", "post_command",
	"apple_storefront", "auto_sync_enabled", "auto_sync_hour", "auto_sync_minute", "auto_sync_days", "allow_16bit_fallback",
}

// renamed maps an old key to its free-app name.
var renamed = map[string]string{
	"download_path": "library", "output_format": "format", "replaygain_enabled": "replaygain", "verify_audio_enabled": "verify_audio",
}

var freeSources = []string{"deezer", "tidal", "amazon", "qobuz", "apple", "youtube", "jiosaavn", "netease", "netease_flac"}

func readJSON(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(b) > maxFile {
		return errors.New("file unreadable or too large")
	}
	return json.Unmarshal(b, v)
}

// Read parses the old config.json and history.json in dir. A missing file is not an error; a
// malformed config.json is (nothing may be imported from a file we cannot trust). A malformed
// history.json is skipped.
func Read(dir string) (Old, error) {
	var o Old
	o.Settings = map[string]any{}
	var cfg map[string]any
	if err := readJSON(filepath.Join(dir, "config.json"), &cfg); err == nil {
		o.HasConfig = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return Old{}, errors.New("the old config.json is not valid JSON")
	}
	o.fromConfig(cfg)
	var hist []Entry
	if err := readJSON(filepath.Join(dir, "history.json"), &hist); err == nil {
		o.HasHistory = true
		for _, e := range hist {
			if e.Sources == nil {
				e.Sources = map[string]int{}
			}
			o.History = append(o.History, e)
		}
	}
	return o, nil
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }

func (o *Old) fromConfig(cfg map[string]any) {
	for _, k := range same {
		if v, ok := cfg[k]; ok && v != nil {
			o.Settings[k] = v
		}
	}
	for from, to := range renamed {
		if v, ok := cfg[from]; ok && v != nil {
			o.Settings[to] = v
		}
	}
	// v2 output formats with a pinned depth (lossless-16/24, alac-16/24) and its aliases
	if v, ok := o.Settings["format"].(string); ok {
		if m, ok := map[string]string{"lossless-24": "flac24", "lossless-16": "flac16", "alac-24": "alac24", "alac-16": "alac16",
			"lossless": "flac", "source": "flac", "m4a": "aac"}[strings.ToLower(v)]; ok {
			o.Settings["format"] = m
		}
	}
	// A nil template means "keep the default"; an empty one is a flat layout and is copied.
	if v, ok := cfg["folder_structure_template"]; ok && v != nil {
		o.Settings["folder_structure_template"] = v
	} else if legacy := str(cfg, "album_folder_structure"); legacy != "" {
		o.Settings["folder_structure_template"] = legacyFolder(legacy)
	} else if legacy := str(cfg, "folder_structure"); legacy != "" {
		o.Settings["folder_structure_template"] = legacyFolder(legacy)
	}
	if ff := str(cfg, "filename_format"); ff != "" {
		if str(cfg, "single_track_filename_template") == "" {
			o.Settings["single_track_filename_template"] = legacySingle(ff)
		}
		if str(cfg, "album_track_filename_template") == "" {
			o.Settings["album_track_filename_template"] = legacyAlbum(ff)
		}
	}
	if d := disabledFrom(cfg); d != nil {
		o.Settings["disabled_sources"] = d
	}
	if order := orderFrom(cfg); order != nil {
		o.Settings["source_mode"], o.Settings["source_order"] = "custom", order
	}
	o.SpDC = str(cfg, "spotify_sp_dc")
	o.AppleUserToken = str(cfg, "apple_music_user_token")
	o.AppleDevToken = str(cfg, "apple_authorization_token")
	p := &o.AppPrefs
	p.Theme, p.Mode, p.Font = str(cfg, "theme"), str(cfg, "mode"), str(cfg, "font")
	p.CustomBase, p.CustomAccent, p.NotifySound = str(cfg, "custom_base"), str(cfg, "custom_accent"), str(cfg, "notify_sound")
	p.NotifyVolume, p.PreviewVolume = intp(cfg["notify_volume"]), intp(cfg["preview_volume"])
	if raw, ok := cfg["tracked_playlists"].([]any); ok {
		seen := map[string]bool{}
		for _, r := range raw {
			m, _ := r.(map[string]any)
			u := str(m, "url")
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			t := Tracked{URL: u, Name: str(m, "name"), LastTrackIDs: []string{}, SyncEnabled: true}
			if ids, ok := m["last_track_ids"].([]any); ok {
				for _, id := range ids {
					if s, ok := id.(string); ok {
						t.LastTrackIDs = append(t.LastTrackIDs, s)
					}
				}
			}
			if ts, ok := m["last_sync_ts"].(float64); ok {
				t.LastSyncTS = int64(ts)
			}
			if b, ok := m["sync_enabled"].(bool); ok { // absent = enabled, as in the Python
				t.SyncEnabled = b
			}
			o.Tracked = append(o.Tracked, t)
		}
	}
}

func intp(v any) *int {
	if f, ok := v.(float64); ok {
		n := int(f)
		return &n
	}
	return nil
}

// disabledFrom turns the old "sources enabled" list into the complement within the free ids.
// Nothing is disabled when the list is absent, empty or names no free source.
func disabledFrom(cfg map[string]any) []string {
	var on []string
	for _, k := range []string{"sources_enabled"} { // v2's download_sources is the source order (orderFrom)
		if l, ok := cfg[k].([]any); ok {
			for _, v := range l {
				if s, ok := v.(string); ok {
					on = append(on, strings.ToLower(strings.TrimSpace(s)))
				}
			}
		}
	}
	if slices.Contains(on, "netease") {
		on = append(on, "netease_flac")
	}
	known := false
	for _, s := range freeSources {
		known = known || slices.Contains(on, s)
	}
	if !known {
		return nil
	}
	off := []string{}
	for _, s := range freeSources {
		if !slices.Contains(on, s) {
			off = append(off, s)
		}
	}
	return off
}

// orderFrom maps v2's chosen download sources (download_sources, else download_source; first =
// tried first) to a custom source order. "auto", or nothing v3 offers (Soulseek), is nil:
// the import then keeps auto mode rather than an empty chain.
func orderFrom(cfg map[string]any) []string {
	var raw []string
	if l, ok := cfg["download_sources"].([]any); ok {
		for _, v := range l {
			if s, ok := v.(string); ok {
				raw = append(raw, s)
			}
		}
	}
	if len(raw) == 0 {
		raw = strings.Split(str(cfg, "download_source"), ",")
	}
	alias := map[string]string{"hifi": "tidal", "anandtidal": "tidal"}
	var order []string
	for _, s := range raw {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "auto" {
			return nil
		}
		if a, ok := alias[s]; ok {
			s = a
		}
		if slices.Contains(format.Sources, s) && !slices.Contains(order, s) {
			order = append(order, s)
		}
	}
	return order
}

// Port of antra_shared migrate_legacy_templates (_legacy_* helpers).
func legacySingle(ff string) string {
	switch ff {
	case "title_only":
		return "{title}"
	case "artist_title":
		return "{artist} - {title}"
	case "title_artist":
		return "{title} - {artist}"
	}
	return "{track} - {title}"
}

func legacyAlbum(ff string) string {
	switch ff {
	case "title_only":
		return "{title}"
	case "artist_title":
		return "{track} - {artist} - {title}"
	case "title_artist":
		return "{track} - {title} - {artist}"
	}
	return "{track} - {title}"
}

func legacyFolder(mode string) string {
	switch strings.ToLower(mode) {
	case "flat":
		return "{album} ({year})/"
	case "year_prefix":
		return "{album_artist}/({year}) {album}/"
	}
	return "{album_artist}/{album} ({year})/"
}

// SameKeys and the renamed targets are the free-app keys the import can set; tests check them against Settings.
func SameKeys() []string {
	k := append([]string{}, same...)
	for _, to := range renamed {
		k = append(k, to)
	}
	return append(k, "folder_structure_template", "disabled_sources", "source_mode", "source_order")
}
