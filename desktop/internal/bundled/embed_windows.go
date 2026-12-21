//go:build windows && bundled

package bundled

import "embed"

// CI puts ffmpeg.exe and fpcalc.exe in bin/ before `wails build -tags bundled`.
//
//go:embed bin/ffmpeg.exe bin/fpcalc.exe
var files embed.FS
