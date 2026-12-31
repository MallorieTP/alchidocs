//go:build !windows

package ocr

import (
	"image"
	"os/exec"
)

func native(func(int, func(*image.Gray) Result) Result) (Result, error) { return Result{}, Unavailable }
func hide(*exec.Cmd)                                                    {}

func supervise() (uint64, error) { return 0, Unavailable }
