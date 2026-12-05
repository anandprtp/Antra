//go:build !windows

package ffmpeg

import "os/exec"

// hide is a no-op: only Windows needs the console window suppressed.
func hide(c *exec.Cmd) { _ = c }
