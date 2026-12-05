// Package media tells what kind of audio file a body is from its first bytes.
package media

import "bytes"

type Kind int

const (
	Unknown Kind = iota
	FLAC
	MP4
	MP3
	Ogg
	WebM
)

func (k Kind) String() string {
	return [...]string{"unknown", "flac", "mp4", "mp3", "ogg", "webm"}[k]
}

// Sniff looks at the first bytes (12 are enough).
func Sniff(h []byte) Kind {
	switch {
	case bytes.HasPrefix(h, []byte("fLaC")):
		return FLAC
	case len(h) >= 8 && string(h[4:8]) == "ftyp":
		return MP4
	case bytes.HasPrefix(h, []byte("ID3")), len(h) >= 2 && h[0] == 0xFF && h[1]&0xE0 == 0xE0:
		return MP3
	case bytes.HasPrefix(h, []byte("OggS")):
		return Ogg
	case bytes.HasPrefix(h, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return WebM
	}
	return Unknown
}
