package watch

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/windows"
)

var (
	procSetConsoleCtrlHandler = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")
	consoleHandler            = sync.OnceValue(func() uintptr { return windows.NewCallback(onConsoleEvent) })
	onStop                    atomic.Pointer[context.CancelFunc]
)

// NotifyStop rend un contexte annulé par Ctrl+C, Ctrl+Pause ou la fermeture du
// terminal, si le programme est attaché à un terminal.
// Le programme est lié sans console et s'attache à celle de son lanceur
// (ui.Streams) : Windows oublie alors l'écoute posée par Go au départ, et Ctrl+C
// tuerait le programme. Il faut donc en poser une nouvelle.
func NotifyStop(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	onStop.Store(&cancel)
	procSetConsoleCtrlHandler.Call(consoleHandler(), 1)
	return ctx, func() {
		procSetConsoleCtrlHandler.Call(consoleHandler(), 0)
		onStop.Store(nil)
		cancel()
	}
}

// onConsoleEvent rend 1 pour dire à Windows que l'évènement est traité.
func onConsoleEvent(event uintptr) uintptr {
	cancel := onStop.Load()
	if cancel == nil {
		return 0
	}
	(*cancel)()
	if event >= windows.CTRL_CLOSE_EVENT {
		// Au retour, Windows arrêterait le programme aussitôt : lui laisser les
		// quelques secondes accordées, il s'arrête de lui-même.
		select {}
	}
	return 1
}
