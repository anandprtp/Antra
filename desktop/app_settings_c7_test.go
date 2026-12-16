package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestC7SettingsKeys(t *testing.T) {
	d := defaultSettings()
	if d.DisabledSources == nil || len(d.DisabledSources) != 0 || d.AutoSyncEnabled || d.AutoSyncHour != 3 ||
		d.AutoSyncMinute != 0 || d.AutoSyncDays != 127 || d.AppleStorefront != "us" {
		t.Fatalf("defaults %+v", d)
	}
	var s Settings
	if err := json.Unmarshal([]byte(`{}`), &s); err != nil || s.AutoSyncHour != 3 || s.AutoSyncDays != 127 || s.AppleStorefront != "us" {
		t.Fatalf("missing keys: %+v %v", s, err)
	}
	for _, c := range []struct {
		in   string
		want func(Settings) bool
	}{
		{`{"disabled_sources":["Deezer"," youtube ","bogus","deezer","netease_flac"]}`, func(s Settings) bool {
			return reflect.DeepEqual(s.DisabledSources, []string{"deezer", "youtube", "netease_flac"})
		}},
		{`{"disabled_sources":"deezer"}`, func(s Settings) bool { return len(s.DisabledSources) == 0 && s.DisabledSources != nil }},
		{`{"auto_sync_enabled":true,"auto_sync_hour":25,"auto_sync_minute":-4,"auto_sync_days":300}`, func(s Settings) bool {
			return s.AutoSyncEnabled && s.AutoSyncHour == 23 && s.AutoSyncMinute == 0 && s.AutoSyncDays == 127
		}},
		{`{"auto_sync_hour":-1,"auto_sync_minute":75,"auto_sync_days":-5}`, func(s Settings) bool {
			return s.AutoSyncHour == 0 && s.AutoSyncMinute == 59 && s.AutoSyncDays == 0
		}},
		{`{"auto_sync_hour":"x","auto_sync_days":"y","auto_sync_enabled":"yes"}`, func(s Settings) bool {
			return s.AutoSyncHour == 3 && s.AutoSyncDays == 127 && !s.AutoSyncEnabled
		}},
		{`{"auto_sync_hour":7,"auto_sync_minute":30,"auto_sync_days":31}`, func(s Settings) bool {
			return s.AutoSyncHour == 7 && s.AutoSyncMinute == 30 && s.AutoSyncDays == 31
		}},
		{`{"apple_storefront":" GB "}`, func(s Settings) bool { return s.AppleStorefront == "gb" }},
		{`{"apple_storefront":"usa"}`, func(s Settings) bool { return s.AppleStorefront == "us" }},
		{`{"apple_storefront":"1a"}`, func(s Settings) bool { return s.AppleStorefront == "us" }},
		{`{"apple_storefront":7}`, func(s Settings) bool { return s.AppleStorefront == "us" }},
	} {
		var s Settings
		if err := json.Unmarshal([]byte(c.in), &s); err != nil || !c.want(s) {
			t.Errorf("%s -> %+v %v", c.in, s, err)
		}
	}
	// a zero Settings (SetSettings from the UI) normalizes to valid values
	z := Settings{}
	z.normalize()
	if z.DisabledSources == nil || z.AppleStorefront != "us" {
		t.Fatalf("zero %+v", z)
	}
}
