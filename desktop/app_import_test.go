package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/autosync"
	"github.com/anandprtp/Antra/desktop/internal/history"
	"github.com/anandprtp/Antra/desktop/internal/legacycfg"
	"github.com/anandprtp/Antra/desktop/internal/secrets"
)

// A v2.0.0 config with fake values only.
const fullOld = `{
 "download_path": "LIB", "output_format": "alac", "replaygain_enabled": true, "verify_audio_enabled": false,
 "sidecar_cue": true, "sidecar_nfo": true, "sidecar_json": false,
 "folder_structure_template": "{album}/", "album_track_filename_template": "{track}. {title}",
 "sources_enabled": ["deezer","qobuz","amazon","netease"], "download_sources": ["amazon","qobuz","hifi"], "apple_storefront": "GB",
 "auto_sync_enabled": true, "auto_sync_hour": 5, "auto_sync_minute": 15, "auto_sync_days": 31,
 "prefer_explicit": false, "title_casing": "upper", "fetch_lyrics": false,
 "antra_api_key": "ak_FAKEKEYFAKEKEYFAKEKEY", "antra_device_token": "at_FAKEDEVICETOKEN",
 "deezer_arl_token": "ARLFAKEARLFAKEARLFAKE", "qobuz_password": "QOBUZPASSFAKE", "qobuz_email": "me@example.com",
 "tidal_access_token": "TIDALFAKETOKENFAKE", "tidal_session_json": "{\"t\":\"TIDALSESSIONFAKE\"}",
 "apple_wvd_path": "C:/wvd/apple.wvd", "amazon_wvd_path": "C:/wvd/amazon.wvd", "amazon_direct_creds_json": "AMZFAKECREDS",
 "max_retries": 9, "strict_format": false, "prevent_lossy_transcode": false, "language": "de", "log_panel_width": 300, "first_run_complete": true,
 "spotify_sp_dc": "SPDCFAKEVALUE123", "apple_music_user_token": "APPLEUSERFAKE123", "apple_authorization_token": "APPLEDEVFAKE1234",
 "theme": "ember", "mode": "dark", "font": "geist", "custom_base": "#101010", "custom_accent": "#ff0000", "notify_sound": "chime", "notify_volume": 40, "preview_volume": 70,
 "tracked_playlists": [{"url":"https://open.spotify.com/playlist/abc","name":"Mix","last_track_ids":["i:1","i:2"],"last_sync_ts":1700000000},
   {"url":"https://open.spotify.com/playlist/off","name":"Off","sync_enabled":false},{"url":"","name":"bad"}]
}`

const oldHistory = `[{"date":"2026-11-02 10:00","url":"https://x/1","title":"A","total":3,"downloaded":2,"failed":1,"skipped":0,"sources":{"tidal":2}},
{"date":"2026-11-01 10:00","url":"https://x/0","title":"B","total":1,"downloaded":1,"failed":0,"skipped":0,"sources":{}}]`

func importRig(t *testing.T, cfg, hist string) (a *App, oldDir, newDir string) {
	t.Helper()
	oldDir = t.TempDir()
	lib := t.TempDir()
	if cfg != "" {
		os.WriteFile(filepath.Join(oldDir, "config.json"), []byte(strings.ReplaceAll(cfg, "LIB", strings.ReplaceAll(lib, `\`, `/`))), 0o600)
	}
	if hist != "" {
		os.WriteFile(filepath.Join(oldDir, "history.json"), []byte(hist), 0o600)
	}
	old := legacyDir
	legacyDir = func() string { return oldDir }
	t.Cleanup(func() { legacyDir = old })
	newDir = t.TempDir()
	st, err := newAccountState("http://127.0.0.1:1", newDir)
	if err != nil {
		t.Fatal(err)
	}
	return &App{acc: st}, oldDir, newDir
}

func readSettings(t *testing.T, dir string) Settings {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestImportKeyMap(t *testing.T) {
	a, _, dir := importRig(t, fullOld, oldHistory)
	rep := a.ImportOld(false)
	if rep.Err != "" {
		t.Fatal(rep.Err)
	}
	s := readSettings(t, dir)
	d := defaultSettings()
	checks := map[string]bool{
		"library":        s.Library != "" && filepath.IsAbs(s.Library),
		"format":         s.Format == "alac",
		"replaygain":     s.ReplayGain,
		"verify_audio":   !s.VerifyAudio,
		"sidecars":       s.SidecarCUE && s.SidecarNFO && !s.SidecarJSON,
		"folder":         s.FolderStructureTemplate == "{album}/",
		"album template": s.AlbumTrackFilenameTemplate == "{track}. {title}",
		"storefront":     s.AppleStorefront == "gb",
		"auto sync":      s.AutoSyncEnabled && s.AutoSyncHour == 5 && s.AutoSyncMinute == 15 && s.AutoSyncDays == 31,
		"same name keys": !s.PreferExplicit && s.TitleCasing == "upper" && !s.FetchLyrics,
		// qobuz is not a free source, so the complement is the free ids that were not enabled
		"disabled": reflect.DeepEqual(s.DisabledSources, []string{"tidal", "apple", "youtube", "jiosaavn"}),
		// v2's chosen sources become a custom order: hifi is TIDAL, Qobuz is not a v3 source
		"source order": s.SourceMode == "custom" && reflect.DeepEqual(s.SourceOrder, []string{"amazon", "tidal"}),
		// absent in the old file: keeps the free default
		"defaults kept": s.SingleTrackFilenameTemplate == d.SingleTrackFilenameTemplate && s.LibraryMode == d.LibraryMode && s.WriteID3v1,
	}
	for k, ok := range checks {
		if !ok {
			t.Errorf("%s wrong: %+v", k, s)
		}
	}
	if rep.AppPrefs.Theme != "ember" || rep.AppPrefs.NotifyVolume == nil || *rep.AppPrefs.NotifyVolume != 40 || *rep.AppPrefs.PreviewVolume != 70 || rep.AppPrefs.CustomAccent != "#ff0000" {
		t.Errorf("app prefs %+v", rep.AppPrefs)
	}
	if rep.Tracked != 2 || rep.History != 2 || rep.Settings == 0 {
		t.Errorf("counts %+v", rep)
	}
	var tr []legacycfg.Tracked
	b, _ := os.ReadFile(filepath.Join(dir, "tracked.json"))
	json.Unmarshal(b, &tr)
	if len(tr) != 2 || !tr[0].SyncEnabled || tr[1].SyncEnabled || tr[0].LastSyncTS != 1700000000 || len(tr[0].LastTrackIDs) != 2 {
		t.Errorf("tracked %+v", tr)
	}
}

func TestImportLegacyTemplatesAndNilTemplate(t *testing.T) {
	a, _, dir := importRig(t, `{"album_folder_structure":"year_prefix","filename_format":"artist_title"}`, "")
	if rep := a.ImportOld(false); rep.Err != "" {
		t.Fatal(rep.Err)
	}
	s := readSettings(t, dir)
	if s.FolderStructureTemplate != "{album_artist}/({year}) {album}/" || s.AlbumTrackFilenameTemplate != "{track} - {artist} - {title}" || s.SingleTrackFilenameTemplate != "{artist} - {title}" {
		t.Errorf("%+v", s)
	}
	// nil template keeps the default, "" is a flat layout, and new keys beat the legacy ones
	a, _, dir = importRig(t, `{"folder_structure_template":null,"album_folder_structure":"flat"}`, "")
	a.ImportOld(false)
	if s := readSettings(t, dir); s.FolderStructureTemplate != "{album} ({year})/" {
		t.Errorf("legacy used when template is null: %q", s.FolderStructureTemplate)
	}
	a, _, dir = importRig(t, `{"folder_structure_template":"","album_folder_structure":"flat","download_path":"relative/path"}`, "")
	a.ImportOld(false)
	if s := readSettings(t, dir); s.FolderStructureTemplate != "" || s.Library != "" {
		t.Errorf("flat/relative: %q lib %q", s.FolderStructureTemplate, s.Library)
	}
}

func TestImportNeverCopiesSecrets(t *testing.T) {
	a, _, dir := importRig(t, fullOld, oldHistory)
	if rep := a.ImportOld(false); rep.Err != "" {
		t.Fatal(rep.Err)
	}
	bad := []string{"ak_FAKEKEY", "at_FAKEDEVICE", "ARLFAKE", "QOBUZPASSFAKE", "me@example.com", "TIDALFAKE", "TIDALSESSIONFAKE", ".wvd", "AMZFAKECREDS"}
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, s := range bad {
			if bytes.Contains(b, []byte(s)) {
				t.Errorf("%s is in %s", s, p)
			}
		}
		// the three kept credentials live only in their own secret files
		for _, s := range []string{"SPDCFAKEVALUE123", "APPLEUSERFAKE123", "APPLEDEVFAKE1234"} {
			if bytes.Contains(b, []byte(s)) && !strings.HasSuffix(p, ".secret") {
				t.Errorf("%s leaked into %s", s, p)
			}
		}
		return nil
	})
	for name, want := range map[string]string{"spotify_sp_dc": "SPDCFAKEVALUE123", "apple_user_token": "APPLEUSERFAKE123", "apple_dev_token": "APPLEDEVFAKE1234"} {
		if b, err := os.ReadFile(filepath.Join(dir, name+".secret")); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
}

func TestImportOnce(t *testing.T) {
	a, _, dir := importRig(t, fullOld, oldHistory)
	if o := a.ImportAvailable(); !o.Available || o.Already || !o.HasSettings || !o.HasHistory || !o.HasTracked || !o.HasAccounts {
		t.Fatalf("offer before %+v", o)
	}
	existing := []byte(`{"format":"mp3"}`)
	os.WriteFile(filepath.Join(dir, "settings.json"), existing, 0o644)
	rep := a.ImportOld(false)
	if rep.Err != "" || rep.Settings != 0 {
		t.Fatalf("%+v", rep)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); !bytes.Equal(b, existing) {
		t.Errorf("settings.json changed without overwrite: %s", b)
	}
	if o := a.ImportAvailable(); !o.Already {
		t.Errorf("not marked imported: %+v", o)
	}
	if rep := a.ImportOld(true); rep.Err != "" || rep.Settings == 0 {
		t.Fatalf("overwrite %+v", rep)
	}
	if s := readSettings(t, dir); s.Format != "alac" {
		t.Errorf("overwrite did not apply: %q", s.Format)
	}
	// a second run adds no duplicate history or tracked rows
	if rep := a.ImportOld(true); rep.History != 0 || rep.Tracked != 0 {
		t.Errorf("duplicates: %+v", rep)
	}
}

func TestImportLeavesOldFiles(t *testing.T) {
	a, old, _ := importRig(t, fullOld, oldHistory)
	cb, _ := os.ReadFile(filepath.Join(old, "config.json"))
	hb, _ := os.ReadFile(filepath.Join(old, "history.json"))
	a.ImportOld(true)
	cb2, _ := os.ReadFile(filepath.Join(old, "config.json"))
	hb2, _ := os.ReadFile(filepath.Join(old, "history.json"))
	if !bytes.Equal(cb, cb2) || !bytes.Equal(hb, hb2) {
		t.Error("old files changed")
	}
	ents, _ := os.ReadDir(old)
	if len(ents) != 2 {
		t.Errorf("new files in the old dir: %v", ents)
	}
}

func TestImportMalformedWritesNothing(t *testing.T) {
	a, _, dir := importRig(t, `{"download_path": `, oldHistory)
	beforeEnts, _ := os.ReadDir(dir)
	before := len(beforeEnts)
	rep := a.ImportOld(true)
	if rep.Err == "" {
		t.Fatal("no error")
	}
	if after, _ := os.ReadDir(dir); len(after) != before {
		t.Errorf("wrote %d new files", len(after)-before)
	}
}

func TestImportOnlyCredentials(t *testing.T) {
	a, _, dir := importRig(t, `{"spotify_sp_dc":"ONLYSPDCFAKE12"}`, "")
	rep := a.ImportOld(false)
	if rep.Err != "" || rep.Settings != 0 || !reflect.DeepEqual(rep.Accounts, []string{"spotify"}) {
		t.Fatalf("%+v", rep)
	}
	if exists(filepath.Join(dir, "settings.json")) {
		t.Error("settings.json written for a credentials-only file")
	}
}

func TestPassthroughKeysExistInSettings(t *testing.T) {
	b, _ := json.Marshal(defaultSettings())
	have := map[string]any{}
	json.Unmarshal(b, &have)
	cfg := map[string]any{}
	for _, k := range legacycfgSame() {
		cfg[k] = 1
	}
	for k := range cfg {
		if _, ok := have[k]; !ok {
			t.Errorf("legacycfg copies %q but Settings has no such key", k)
		}
	}
}

func legacycfgSame() []string { return legacycfg.SameKeys() }

func TestImportSameDirKeepsOldFiles(t *testing.T) { // macOS: old app dir == free app dir
	a, old, _ := importRig(t, fullOld, oldHistory)
	st, err := newAccountState("http://127.0.0.1:1", old)
	if err != nil {
		t.Fatal(err)
	}
	a.acc = st
	snap := func() map[string][]byte {
		m := map[string][]byte{}
		for _, n := range oldAppFiles {
			if b, err := os.ReadFile(filepath.Join(old, n)); err == nil {
				m[n] = b
			}
		}
		return m
	}
	os.WriteFile(filepath.Join(old, "queue.json"), []byte(`{"old":1}`), 0o600)
	before := snap()
	if rep := a.ImportOld(true); rep.Err != "" || rep.History != 2 {
		t.Fatalf("%+v", rep)
	}
	if after := snap(); !reflect.DeepEqual(before, after) {
		t.Error("an old app file changed")
	}
	if !exists(filepath.Join(old, historyFile)) {
		t.Error("history not written to the free file")
	}
	if err := writeNew(filepath.Join(old, "config.json"), []byte("x")); err == nil {
		t.Error("writeNew accepted an old app file name")
	}
}

func TestMergeKeepsUnknownFields(t *testing.T) {
	a, _, dir := importRig(t, fullOld, oldHistory)
	os.WriteFile(filepath.Join(dir, "tracked.json"), []byte(`[{"url":"https://open.spotify.com/playlist/abc","name":"Mine","extra_t":{"k":1}}]`), 0o600)
	os.WriteFile(filepath.Join(dir, historyFile), []byte(`[{"date":"2026-11-02 10:00","url":"https://x/1","row_id":"r7"}]`), 0o600)
	rep := a.ImportOld(false)
	if rep.Err != "" || rep.Tracked != 1 || rep.History != 1 {
		t.Fatalf("%+v", rep)
	}
	for f, want := range map[string]string{"tracked.json": `"extra_t":{"k":1}`, historyFile: `"row_id":"r7"`} {
		if b, _ := os.ReadFile(filepath.Join(dir, f)); !strings.Contains(string(b), want) {
			t.Errorf("%s lost %s: %s", f, want, b)
		}
	}
}

// TestImportReachesOpenStores (I1): an import done while the history and tracked stores are already
// open must survive the next write through those stores.
func TestImportReachesOpenStores(t *testing.T) {
	a, _, _ := importRig(t, fullOld, oldHistory)
	hs, err := a.historyStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.trackedStore(); err != nil {
		t.Fatal(err)
	}
	if rep := a.ImportOld(false); rep.Err != "" || rep.History != 2 || rep.Tracked == 0 {
		t.Fatalf("%+v", rep)
	}
	hs, _ = a.historyStore()
	if err := hs.Add(history.Entry{Date: "2026-12-01T00:00:00Z", Link: "https://x/new"}); err != nil {
		t.Fatal(err)
	}
	ts, _ := a.trackedStore()
	if err := ts.Upsert(autosync.Tracked{URL: "https://x/newlist"}); err != nil {
		t.Fatal(err)
	}
	if n := len(history.Open(filepath.Join(a.acc.dir, history.FileName)).List()); n != 3 {
		t.Errorf("history on disk has %d entries, want 3 (2 imported + 1 new)", n)
	}
	got := map[string]bool{}
	for _, tr := range autosync.OpenStore(filepath.Join(a.acc.dir, "tracked.json")).List() {
		got[tr.URL] = true
	}
	if !got["https://open.spotify.com/playlist/abc"] || !got["https://x/newlist"] {
		t.Errorf("tracked on disk: %v", got)
	}
}

// TestImportKeepsStoredSecrets (M3): even "Bring everything over" never replaces a connection the
// user already made in this app; it only fills the missing ones.
func TestImportKeepsStoredSecrets(t *testing.T) {
	a, _, dir := importRig(t, fullOld, oldHistory)
	if err := secrets.Open(dir).Set("spotify_sp_dc", "NEWERSPDCFAKE99"); err != nil {
		t.Fatal(err)
	}
	rep := a.ImportOld(true)
	if rep.Err != "" {
		t.Fatal(rep.Err)
	}
	if v := secrets.Open(dir).Get("spotify_sp_dc"); v != "NEWERSPDCFAKE99" {
		t.Error("the stored Spotify connection was replaced")
	}
	if !reflect.DeepEqual(rep.Accounts, []string{"apple"}) {
		t.Errorf("accounts %v", rep.Accounts)
	}
}

// TestImportPartialMarksImported (M4): when some items were written before a later step failed, the
// import is marked done so the app does not offer it again by itself (and overwrite settings again).
func TestImportPartialMarksImported(t *testing.T) {
	a, _, dir := importRig(t, fullOld, oldHistory)
	os.WriteFile(filepath.Join(dir, "tracked.json"), []byte("{not json"), 0o644)
	rep := a.ImportOld(false)
	if rep.Err == "" || rep.Settings == 0 {
		t.Fatalf("%+v", rep)
	}
	if !a.ImportAvailable().Already {
		t.Error("a partial import is offered again as if nothing was written")
	}
}

// TestImportSurvivesInFlightWriter: a history or tracked write that already holds its store when the import
// runs (recordHistory mid-call, an auto-sync Upsert) must not write the pre-import list back over the import.
func TestImportSurvivesInFlightWriter(t *testing.T) {
	a, _, _ := importRig(t, fullOld, oldHistory)
	hs, err := a.historyStore() // held across the import, as an in-flight recordHistory holds it
	if err != nil {
		t.Fatal(err)
	}
	ts, err := a.trackedStore()
	if err != nil {
		t.Fatal(err)
	}
	if rep := a.ImportOld(false); rep.Err != "" || rep.History != 2 || rep.Tracked == 0 {
		t.Fatalf("%+v", rep)
	}
	if err := hs.Add(history.Entry{Date: "2026-12-01T00:00:00Z", Link: "https://x/new"}); err != nil {
		t.Fatal(err)
	}
	if err := ts.Upsert(autosync.Tracked{URL: "https://x/newlist"}); err != nil {
		t.Fatal(err)
	}
	if n := len(history.Open(filepath.Join(a.acc.dir, history.FileName)).List()); n != 3 {
		t.Errorf("history on disk has %d entries, want 3 (2 imported + 1 written by the held store)", n)
	}
	got := map[string]bool{}
	for _, tr := range autosync.OpenStore(filepath.Join(a.acc.dir, "tracked.json")).List() {
		got[tr.URL] = true
	}
	if !got["https://open.spotify.com/playlist/abc"] || !got["https://x/newlist"] {
		t.Errorf("tracked on disk lost the import or the new entry: %v", got)
	}
}
