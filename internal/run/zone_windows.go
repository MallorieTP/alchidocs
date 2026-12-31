package run

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

// zoneStream est le flux caché où Windows note d'où vient un fichier. Office et le
// lecteur PDF ouvrent en mode protégé un fichier venu d'Internet.
const zoneStream = ":Zone.Identifier"

// zoneOf rend la zone d'où vient un fichier si elle n'est pas sûre : 3 (Internet) ou 4
// (sites sensibles). Sinon, ou si le flux ne peut pas être lu, 0.
func zoneOf(path string) int {
	p, err := windows.UTF16PtrFromString(path + zoneStream)
	if err != nil {
		return 0
	}
	// L'original peut déjà être ouvert avec le droit de retrait.
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0
	}
	f := os.NewFile(uintptr(h), path+zoneStream)
	defer f.Close()
	text, _ := io.ReadAll(io.LimitReader(f, 4<<10))
	for line := range strings.Lines(string(text)) {
		key, value, _ := strings.Cut(line, "=")
		if !strings.EqualFold(strings.TrimSpace(key), "ZoneId") {
			continue
		}
		if zone, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && (zone == 3 || zone == 4) {
			return zone
		}
	}
	return 0
}

// markZone note la zone sur le PDF, si possible : certains partages n'ont pas de flux.
func markZone(path string, zone int) {
	if zone != 0 {
		_ = os.WriteFile(path+zoneStream, fmt.Appendf(nil, "[ZoneTransfer]\r\nZoneId=%d\r\n", zone), 0o644)
	}
}
