//go:build !windows

package rendu

func native([]byte, Options, func(int, func(int) ([]byte, error)) error) error { return ErrUnsupported }
