//go:build !windows

package main

import (
	"context"
	"errors"
)

func serve() int { return 2 }

func render(context.Context, []byte) ([]byte, error) {
	return nil, errors.New("conversion bureautique refusée sans isolation Windows")
}
