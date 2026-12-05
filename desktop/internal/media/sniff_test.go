package media

import "testing"

func TestSniff(t *testing.T) {
	for name, c := range map[string]struct {
		in   []byte
		want Kind
	}{
		"flac":  {[]byte("fLaC\x00\x00\x00\x22"), FLAC},
		"mp4":   {[]byte("\x00\x00\x00\x20ftypM4A "), MP4},
		"id3":   {[]byte("ID3\x04\x00"), MP3},
		"sync":  {[]byte{0xFF, 0xFB, 0x90, 0x00}, MP3},
		"ogg":   {[]byte("OggS\x00\x02"), Ogg},
		"webm":  {[]byte{0x1A, 0x45, 0xDF, 0xA3, 1}, WebM},
		"three": {[]byte("fLa"), Unknown},
		"empty": {nil, Unknown},
		"junk":  {[]byte("<html>"), Unknown},
		"ff":    {[]byte{0xFF, 0x1F}, Unknown},
	} {
		if got := Sniff(c.in); got != c.want {
			t.Errorf("%s: got %v want %v", name, got, c.want)
		}
	}
	if MP4.String() != "mp4" || Unknown.String() != "unknown" {
		t.Error("String")
	}
}
