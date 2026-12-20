package freelane

import (
	"encoding/base64"
	"testing"
)

func TestStoreUsername(t *testing.T) {
	s := NewStore(t.TempDir())
	if s.Username() != "" {
		t.Fatal("no at.json: empty")
	}
	tok := func(payload string) string {
		return "at_" + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".c2ln"
	}
	for _, c := range []struct{ at, want string }{
		{tok(`{"uid":7,"usr":"anand","v":1}`), "anand"},
		{tok(`{"uid":7,"usr":"  bad\u0007name  "}`), "badname"},
		{tok(`{"uid":7,"usr":"` + "abcdefghij" + "abcdefghij" + "abcdefghij" + "abcdefghij" + `xyz"}`), "abcdefghij" + "abcdefghij" + "abcdefghij" + "abcdefghij"},
		{tok(`{"uid":7}`), ""},
		{"at_notbase64!.sig", ""},
		{"at_nodot", ""},
	} {
		if err := s.SaveAT(c.at); err != nil {
			t.Fatal(err)
		}
		if got := s.Username(); got != c.want {
			t.Errorf("%q: %q, want %q", c.at, got, c.want)
		}
	}
}
