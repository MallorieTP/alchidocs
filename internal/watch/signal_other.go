//go:build !windows

package watch

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// NotifyStop rend un contexte annulé par Ctrl+C ou SIGTERM, le signal de
// « docker stop ».
func NotifyStop(parent context.Context) (context.Context, context.CancelFunc) {
	// Écrire le journal sur une sortie fermée ne doit pas arrêter le programme.
	signal.Ignore(syscall.SIGPIPE)
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
}
