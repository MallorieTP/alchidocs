//go:build !windows && !linux

package imgload

import "math"

// availableMemory : aucun contrôle hors de Windows et de Linux.
func availableMemory() uint64 { return math.MaxUint64 }
