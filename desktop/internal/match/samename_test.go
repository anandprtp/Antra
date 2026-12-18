package match

import "testing"

func TestSameName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"The Killers", "the killers", true},
		{"Beyoncé", "Beyonce", true},
		{"The Killers", "The Killers Tribute Band", false},
		{"Queen", "Queens of the Stone Age", false},
		{"", "", false},
	} {
		if got := SameName(c.a, c.b); got != c.want {
			t.Errorf("SameName(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
