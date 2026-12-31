//go:build !windows

package linktest

import "errors"

func withoutRight(_, _ string) error { return errors.ErrUnsupported }
