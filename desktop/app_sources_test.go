package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSourceModeNormalize(t *testing.T) {
	cases := []struct {
		in    string
		mode  string
		order []string
	}{
		{`{}`, "auto", []string{}},
		{`{"source_mode":"custom","source_order":["Amazon","tidal","amazon","qobuz","netease_flac"]}`, "custom", []string{"amazon", "tidal", "qobuz"}},
		{`{"source_mode":"custom","source_order":[]}`, "auto", []string{}},                // empty chain guard
		{`{"source_mode":"custom","source_order":["soulseek"]}`, "auto", []string{}},      // nothing known left
		{`{"source_mode":"weird","source_order":["deezer"]}`, "auto", []string{"deezer"}}, // the order is kept for later
		{`{"source_mode":"custom","source_order":"deezer"}`, "auto", []string{}},          // wrong type
	}
	for _, c := range cases {
		var s Settings
		if err := json.Unmarshal([]byte(c.in), &s); err != nil {
			t.Fatal(err)
		}
		if s.SourceMode != c.mode || !reflect.DeepEqual(s.SourceOrder, c.order) {
			t.Errorf("%s: got %q %v", c.in, s.SourceMode, s.SourceOrder)
		}
	}
}

func TestCustomOrderOnlyInCustomMode(t *testing.T) {
	s := defaultSettings()
	s.SourceOrder = []string{"tidal"}
	if s.customOrder() != nil {
		t.Fatal("auto mode passed an order to the job")
	}
	s.SourceMode = "custom"
	if !reflect.DeepEqual(s.customOrder(), []string{"tidal"}) {
		t.Fatal(s.customOrder())
	}
	if got := (&App{}).SourcesFor("flac", true); !reflect.DeepEqual(got, []string{"tidal", "qobuz", "amazon", "deezer", "apple", "netease"}) {
		t.Fatal(got)
	}
	if got := (&App{}).SourcesFor("flac24", false); !reflect.DeepEqual(got, []string{"tidal", "qobuz", "amazon", "apple"}) {
		t.Fatal(got)
	}
}
