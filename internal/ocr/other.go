//go:build !windows

package ocr

import "image"

func native(func(int, func(*image.Gray) Result) Result) (Result, error) { return Result{}, Unavailable }
