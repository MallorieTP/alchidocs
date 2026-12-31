package main

import (
	"golang.org/x/sys/unix"

	"alchidocs/internal/imgload"
)

// hardMemoryCap est 1 Go au-dessus de ce que le programme se permet : Linux compte aussi la
// mémoire que Go lui a rendue. À 4 Go, un travail que le contrôle de mémoire accepte
// pourrait être arrêté.
const hardMemoryCap = imgload.MemoryCap + 1<<30

// capMemory pose une limite de mémoire à ce processus, et dit si elle est en place. C'est
// un filet : Linux peut laisser dépasser limit de la taille d'une demande, et le plafond
// exact reste celui du conteneur ou du service. RLIMIT_AS ne conviendrait pas : Go réserve
// bien plus d'adresses qu'il ne prend de mémoire. Seule la limite souple est posée, et une
// limite déjà plus basse est gardée.
func capMemory(limit uint64) bool {
	var r unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_DATA, &r) != nil {
		return false
	}
	if r.Cur <= limit {
		return true
	}
	r.Cur = limit
	return unix.Setrlimit(unix.RLIMIT_DATA, &r) == nil
}
