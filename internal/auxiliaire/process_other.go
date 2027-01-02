//go:build !windows

package auxiliaire

import "os/exec"

func hide(*exec.Cmd)             {}
func supervise() (uint64, error) { return 0, ErrNoCap }
