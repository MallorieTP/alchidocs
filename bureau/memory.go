package main

import (
	"runtime/debug"

	"alchidocs/internal/imgload"
)

// limitMemory empêche le programme de prendre toute la mémoire du PC. Go rend d'abord la
// mémoire plus tôt, en approchant du plafond ; au-delà, le système la refuse et le
// programme s'arrête. Rend faux si ce plafond dur n'est pas posé.
func limitMemory() bool {
	debug.SetMemoryLimit(imgload.SoftMemoryCap)
	return capMemory(hardMemoryCap)
}
