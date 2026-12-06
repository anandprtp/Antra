//go:build !windows

package verify

import "os/exec"

func hide(c *exec.Cmd) { _ = c }
