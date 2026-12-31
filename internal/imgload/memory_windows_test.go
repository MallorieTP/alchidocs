package imgload

import "testing"

// La réserve la plus basse décide, que ce soit la mémoire physique ou ce que le
// programme peut encore réserver.
func TestMemoryStatusAvailable(t *testing.T) {
	for _, c := range []struct{ phys, commit, want uint64 }{
		{1 << 30, 8 << 30, 1 << 30},
		{8 << 30, 1 << 30, 1 << 30},
		{5, 5, 5},
	} {
		if got := (memoryStatusEx{availPhys: c.phys, availPageFile: c.commit}).available(); got != c.want {
			t.Errorf("physique %d, engagement %d : %d, attendu %d", c.phys, c.commit, got, c.want)
		}
	}
}
