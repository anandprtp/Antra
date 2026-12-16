package applog

import (
	"strings"
	"testing"
)

func TestRedactCredentials(t *testing.T) {
	for _, c := range []struct{ in, gone string }{
		{"Cookie sp_dc=AQCfakeCookieValue_123; Path=/", "AQCfakeCookieValue_123"},
		{"token answer sp_dc=AQDfake456", "AQDfake456"},
		{"Music-User-Token: AnFakeUserTok789", "AnFakeUserTok789"},
		{"music-user-token=AnFakeUserTok790", "AnFakeUserTok790"},
		{`headers {"media-user-token":"AnFakeUserTok791"}`, "AnFakeUserTok791"},
		{"media-user-token: AnFakeUserTok792", "AnFakeUserTok792"},
		{"GET /x?media-user-token=AnFakeUserTok793&a=1", "AnFakeUserTok793"},
		{"client-token: AAfakeClientTok794", "AAfakeClientTok794"},
	} {
		got := Redact(c.in)
		if strings.Contains(got, c.gone) {
			t.Errorf("%q -> %q", c.in, got)
		}
	}
	for _, keep := range []string{"downloaded 12 tracks from deezer", "the music user token was refused", "media folder ok"} {
		if Redact(keep) != keep {
			t.Errorf("changed harmless %q -> %q", keep, Redact(keep))
		}
	}
	RegisterSecret("FakeHeldSecretValue_xyz")
	RegisterSecret("ab") // too short to redact safely: ignored
	got := Redact("x FakeHeldSecretValue_xyz y ab")
	if strings.Contains(got, "FakeHeldSecretValue_xyz") || !strings.HasSuffix(got, " y ab") {
		t.Fatalf("held secret: %q", got)
	}
	r := NewRing()
	r.Write([]byte("line FakeHeldSecretValue_xyz\n"))
	if strings.Contains(r.Text(), "FakeHeldSecretValue_xyz") {
		t.Fatal("ring kept held secret")
	}
}
