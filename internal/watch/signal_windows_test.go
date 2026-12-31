package watch

import (
	"context"
	"testing"
)

// Ctrl+C (0) et Ctrl+Pause (1) annulent le contexte ; après cancel, l'évènement
// est laissé aux autres.
func TestNotifyStop(t *testing.T) {
	for _, event := range []uintptr{0, 1} {
		ctx, cancel := NotifyStop(context.Background())
		if ctx.Err() != nil {
			t.Fatal("contexte déjà annulé")
		}
		if onConsoleEvent(event) != 1 || ctx.Err() == nil {
			t.Errorf("évènement %d sans effet", event)
		}
		cancel()
		if onConsoleEvent(event) != 0 {
			t.Errorf("évènement %d retenu après la fin", event)
		}
	}
}
