// Package format holds the output formats and the source ladder each one tries in order.
package format

// Format is an output container and codec the user can ask for.
type Format string

const (
	FLAC   Format = "flac"
	FLAC24 Format = "flac24"
	FLAC16 Format = "flac16"
	ALAC   Format = "alac"
	ALAC24 Format = "alac24"
	ALAC16 Format = "alac16"
	AAC    Format = "aac"
	Opus   Format = "opus"
	MP3    Format = "mp3"
)

// Kind says whether a step asks the gateway or a direct source.
type Kind int

const (
	Gateway Kind = iota
	Direct
)

// Step is one source to try. Service is a gateway service name, or a direct source
// name (youtube, jiosaavn, netease). Quality is empty for direct steps.
type Step struct {
	Kind       Kind
	Service    string
	Quality    string
	NeedsApple bool
}

// Options tunes the ladder.
type Options struct {
	Allow16  bool
	Disabled map[string]bool // service or direct-source names whose steps are skipped (C7-R13)
}

// Parse maps a string to a Format. Unknown or empty values give FLAC.
func Parse(s string) Format {
	switch Format(s) {
	case FLAC24, FLAC16, ALAC, ALAC24, ALAC16, AAC, Opus, MP3:
		return Format(s)
	}
	return FLAC
}

// Ext is the file extension for the format.
func (f Format) Ext() string {
	switch f {
	case ALAC, ALAC24, ALAC16, AAC:
		return ".m4a"
	case Opus:
		return ".opus"
	case MP3:
		return ".mp3"
	}
	return ".flac"
}

// Lossless reports whether the format keeps every bit of the source.
func (f Format) Lossless() bool {
	switch f {
	case FLAC, FLAC24, FLAC16, ALAC, ALAC24, ALAC16:
		return true
	}
	return false
}

// Bits is the bit depth a lossless format pins (24 or 16), 0 for "best available" and lossy.
func (f Format) Bits() int {
	switch f {
	case FLAC24, ALAC24:
		return 24
	case FLAC16, ALAC16:
		return 16
	}
	return 0
}

func gw(service, quality string) Step {
	return Step{Kind: Gateway, Service: service, Quality: quality}
}

func direct(name string) Step {
	return Step{Kind: Direct, Service: name}
}

// flac16Steps is the 16-bit ladder shared by several formats.
var flac16Steps = []Step{
	gw("deezer", "lossless"),
	gw("tidal", "lossless"),
	gw("amazon", "lossless"),
	gw("qobuz", "lossless"),
	direct("netease"),
}

// Ladder returns the steps to try for f, in order, without the disabled sources.
func Ladder(f Format, o Options) []Step {
	all := ladder(f, o)
	if len(o.Disabled) == 0 {
		return all
	}
	kept := all[:0:0]
	for _, s := range all {
		if !o.Disabled[s.Service] {
			kept = append(kept, s)
		}
	}
	return kept
}

func ladder(f Format, o Options) []Step {
	switch f {
	case FLAC16:
		return append([]Step(nil), flac16Steps...)
	case FLAC24:
		steps := []Step{gw("tidal", "hires"), gw("qobuz", "hires"), gw("amazon", "hires")} // v2 order: Qobuz often has the higher master (24/88.2-192 vs Amazon 24/48)
		if o.Allow16 {
			steps = append(steps, flac16Steps...)
		}
		return steps
	case ALAC, ALAC16:
		return append([]Step{{Kind: Gateway, Service: "apple", Quality: "lossless", NeedsApple: true}}, flac16Steps...)
	case ALAC24: // the 24-bit FLAC sources (converted without loss) before Apple, whose ALAC may be 16-bit:
		// with the 16-bit fallback on, Apple first kept a 16-bit body while a 24-bit one was available
		steps := []Step{gw("tidal", "hires"), gw("qobuz", "hires"), gw("amazon", "hires"), {Kind: Gateway, Service: "apple", Quality: "lossless", NeedsApple: true}}
		if o.Allow16 {
			steps = append(steps, flac16Steps...)
		}
		return steps
	case AAC:
		steps := []Step{{Kind: Gateway, Service: "apple", Quality: "aac", NeedsApple: true}, gw("tidal", "aac")}
		return append(steps, flac16Steps...)
	case Opus:
		steps := append([]Step{gw("amazon", "opus")}, flac16Steps...)
		return append(steps, direct("youtube"))
	case MP3:
		return []Step{
			gw("deezer", "mp3"),
			gw("qobuz", "mp3"),
			direct("netease"),
			gw("deezer", "lossless"),
			gw("tidal", "lossless"),
			gw("amazon", "lossless"),
			gw("qobuz", "lossless"),
			direct("youtube"),
			direct("jiosaavn"),
		}
	}
	// FLAC
	return []Step{
		gw("tidal", "hires"),
		gw("qobuz", "hires"),
		gw("amazon", "hires"),
		gw("deezer", "lossless"),
		gw("tidal", "lossless"),
		gw("amazon", "lossless"),
		gw("qobuz", "lossless"),
		direct("netease"),
	}
}

// Sources are the services and direct sources a custom source order may name, in the order
// Settings lists them.
var Sources = []string{"tidal", "qobuz", "amazon", "deezer", "apple", "netease", "youtube", "jiosaavn"}

// Offers says which of Sources can give f in a custom order.
func Offers(f Format, o Options) []string {
	var out []string
	for _, src := range Sources {
		if len(sourceSteps(f, o, src)) > 0 {
			out = append(out, src)
		}
	}
	return out
}

// Custom returns the steps of the chosen sources only, source by source in the user's order,
// and the chosen sources that have no step for f. Disabled is ignored: the order itself is the
// user's choice.
func Custom(f Format, o Options, order []string) (steps []Step, missing []string) {
	for _, src := range order {
		s := sourceSteps(f, o, src)
		if len(s) == 0 {
			missing = append(missing, src)
		}
		steps = append(steps, s...)
	}
	return steps, missing
}

// sourceSteps is everything one source can give for f, best first, within what the free gateway
// serves (deezer lossless|mp3, tidal hires|lossless|aac, amazon hires|lossless|opus, qobuz
// hires|lossless|mp3, apple lossless|aac). A lossy target from a lossless body is encoded; a lossless one is converted
// without loss (FLAC <-> ALAC, 24 -> 16 bit). Lossy bodies are never re-encoded to another codec.
func sourceSteps(f Format, o Options, src string) []Step {
	switch f { // ALAC at a pinned depth takes what FLAC at that depth takes
	case ALAC24:
		f = FLAC24
	case ALAC16:
		f = FLAC16
	}
	apple := func(q string) Step { return Step{Kind: Gateway, Service: "apple", Quality: q, NeedsApple: true} }
	switch src {
	case "tidal", "amazon", "qobuz":
		hires, cd := gw(src, "hires"), gw(src, "lossless")
		switch f {
		case FLAC, ALAC:
			return []Step{hires, cd}
		case FLAC24:
			if o.Allow16 {
				return []Step{hires, cd}
			}
			return []Step{hires}
		case FLAC16:
			return []Step{cd}
		case MP3:
			if src == "qobuz" { // Qobuz has MP3 320 itself
				return []Step{gw(src, "mp3"), cd}
			}
			return []Step{cd}
		case AAC:
			if src == "tidal" {
				return []Step{gw(src, "aac"), cd}
			}
			return []Step{cd}
		case Opus:
			if src == "amazon" {
				return []Step{gw(src, "opus"), cd}
			}
			return []Step{cd}
		}
	case "deezer":
		switch {
		case f == MP3:
			return []Step{gw(src, "mp3"), gw(src, "lossless")}
		case f == FLAC24 && !o.Allow16:
			return nil
		}
		return []Step{gw(src, "lossless")}
	case "apple":
		if f == AAC {
			return []Step{apple("aac"), apple("lossless")}
		}
		return []Step{apple("lossless")} // FLAC24 without 16-bit: a 16-bit body is refused with a reason
	case "netease":
		if f == FLAC24 && !o.Allow16 {
			return nil
		}
		return []Step{direct(src)}
	case "youtube":
		if f == Opus || f == MP3 {
			return []Step{direct(src)}
		}
	case "jiosaavn":
		if f == MP3 {
			return []Step{direct(src)}
		}
	}
	return nil
}
