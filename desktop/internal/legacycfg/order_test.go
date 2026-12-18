package legacycfg

import (
	"reflect"
	"testing"
)

func TestOrderFrom(t *testing.T) {
	cases := []struct {
		cfg  map[string]any
		want []string
	}{
		{map[string]any{"download_sources": []any{"amazon", "hifi", "qobuz"}}, []string{"amazon", "tidal", "qobuz"}},
		{map[string]any{"download_sources": []any{"Deezer", "tidal", "anandtidal"}}, []string{"deezer", "tidal"}},
		{map[string]any{"download_sources": []any{"auto"}}, nil},
		{map[string]any{"download_sources": []any{"qobuz", "soulseek"}}, []string{"qobuz"}},
		{map[string]any{"download_sources": []any{"soulseek"}}, nil}, // nothing v3 offers: auto, never an empty chain
		{map[string]any{"download_sources": []any{}, "download_source": "apple"}, []string{"apple"}},
		{map[string]any{"download_source": "custom"}, nil},
		{map[string]any{}, nil},
	}
	for _, c := range cases {
		if got := orderFrom(c.cfg); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %v want %v", c.cfg, got, c.want)
		}
	}
}

// v2's output formats with a pinned depth keep that depth (they used to fall back to FLAC best).
func TestV2OutputFormats(t *testing.T) {
	for v2, want := range map[string]string{"alac-24": "alac24", "alac-16": "alac16", "lossless-24": "flac24", "lossless-16": "flac16",
		"lossless": "flac", "source": "flac", "m4a": "aac", "alac": "alac", "mp3": "mp3"} {
		var o Old
		o.Settings = map[string]any{}
		o.fromConfig(map[string]any{"output_format": v2})
		if o.Settings["format"] != want {
			t.Errorf("%s: got %v want %s", v2, o.Settings["format"], want)
		}
	}
}
