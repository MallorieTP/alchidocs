//go:build !windows

package main

// Un conteneur minimal n'a pas de fuseaux horaires : sans eux, TZ=Europe/Paris
// serait ignoré et les dates seraient en temps universel.
import _ "time/tzdata"
