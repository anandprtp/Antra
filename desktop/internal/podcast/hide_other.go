//go:build !windows

package podcast

import "os/exec"

func hide(c *exec.Cmd) { _ = c }
