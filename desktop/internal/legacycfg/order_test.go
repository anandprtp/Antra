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
		{map[string]any{"download_sources": []any{"amazon", "hifi", "qobuz"}}, []string{"amazon", "tidal"}},
		{map[string]any{"download_sources": []any{"Deezer", "tidal", "anandtidal"}}, []string{"deezer", "tidal"}},
		{map[string]any{"download_sources": []any{"auto"}}, nil},
		{map[string]any{"download_sources": []any{"qobuz", "soulseek"}}, nil}, // nothing v3 offers: auto, never an empty chain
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
