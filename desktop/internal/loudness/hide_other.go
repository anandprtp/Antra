//go:build !windows

package loudness

import "os/exec"

func hide(c *exec.Cmd) { _ = c }
