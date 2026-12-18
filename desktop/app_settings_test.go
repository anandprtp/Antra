package main

import (
	"os"
	"reflect"
	"testing"
)

// tableDefaults is the Settings table of the C5 plan, key by key.
func tableDefaults(lib string) Settings {
	return Settings{Library: lib, Format: "flac", PreferExplicit: true, Allow16: true,
		FolderStructureTemplate: "{album_artist}/{year} - {album}/", AlbumTrackFilenameTemplate: "{track} - {title}",
		SingleTrackFilenameTemplate: "{artist} - {title}", SingleTrackStructure: "album", MultiDiscHandling: "prefix",
		TrackNumberPadding: 2, IllegalCharacterReplacement: "_", WhitespaceHandling: "preserve",
		TitleCasing: "nothing", ArtistCasing: "nothing", FeaturedArtistsMode: "nothing", RemoveDuplicateArtists: true,
		MultiArtistSeparator: "default", AlbumVariousArtists: true, FilenameConflictBehavior: "skip",
		LibraryMode: "smart_dedup", PlaylistStorageMode: "playlist_folder", PlaylistRenumber: true, PlaylistPruneOrphans: "ask",
		DisabledTags: []string{}, WriteAntraTags: true, DateFormat: "iso", WriteID3v1: true, EmbeddedArtworkSize: 1000,
		JPEGImageQuality: 90, LocalArtworkFormat: "jpg", CoverImageTemplate: "cover", ArtistImageTemplate: "folder",
		FetchLyrics: true, VerifyAudio: true, VerifyAudioThreshold: 0.35, PostCommandMode: "track", PostCommandTimeout: 30,
		DisabledSources: []string{}, SourceMode: "auto", SourceOrder: []string{}, AutoSyncHour: 3, AutoSyncDays: 127, AppleStorefront: "us", CheckUpdates: true}
}

func TestSettingsDefaultsAndOldFile(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	p, _ := r.a.settingsPath()
	os.WriteFile(p, []byte(`{"library":`+strconvQuote(lib)+`,"format":"flac"}`), 0o644)
	if got, want := r.a.Settings(), tableDefaults(lib); !reflect.DeepEqual(got, want) {
		t.Fatalf("old file\n got %+v\nwant %+v", got, want)
	}
	junk := `{"library":` + strconvQuote(lib) + `,"format":"flac","track_number_padding":"x","jpeg_image_quality":500,
		"playlist_prune_orphans":"maybe","multi_disc_handling":"weird","post_command_timeout":-4,"local_artwork_format":"gif",
		"date_format":7,"playlist_renumber":"yes","embedded_artwork_size":-1,"post_command_mode":"forever",
		"library_mode":"x","playlist_storage_mode":"y","filename_conflict_behavior":"z","whitespace_handling":"q",
		"multi_artist_separator":"|","local_artwork_size":-3,"disabled_tags":"title"}`
	os.WriteFile(p, []byte(junk), 0o644)
	if got, want := r.a.Settings(), tableDefaults(lib); !reflect.DeepEqual(got, want) {
		t.Fatalf("junk\n got %+v\nwant %+v", got, want)
	}
	os.WriteFile(p, []byte(`{"library":`+strconvQuote(lib)+`,"verify_audio_threshold":9,"disabled_tags":["nope","title"],"whitespace_handling":"keep","filename_conflict_behavior":"retag"}`), 0o644)
	s := r.a.Settings()
	if s.VerifyAudioThreshold != 0.45 || !reflect.DeepEqual(s.DisabledTags, []string{"title"}) || s.WhitespaceHandling != "preserve" || s.FilenameConflictBehavior != "tag_only" {
		t.Fatalf("%+v", s)
	}
	cfg, _ := r.a.jobConfig()
	if !cfg.Files.Lyrics || !cfg.Files.Verify || !cfg.Files.Tags.Disabled["title"] || cfg.Files.Prune != "ask" || cfg.Root != lib {
		t.Fatalf("job config %+v", cfg.Files)
	}
	o := r.a.libraryOptions(s)
	if !o.Renumber || o.Conflict != "tag_only" || o.Naming.FolderStructureTemplate != "{album_artist}/{year} - {album}/" {
		t.Fatalf("library options %+v", o)
	}
}
