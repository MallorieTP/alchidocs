package imgload

import (
	"math"
	"testing"
)

const meminfo = "MemTotal:       16316412 kB\nMemFree:          512000 kB\nMemAvailable:    8000000 kB\nBuffers:            1024 kB\n"

// Extraits de memory.stat : la v1 donne aussi un « inactive_file » sans les
// sous-groupes, qui ne doit pas être pris.
func statV2(inactive string) string {
	return "anon 73400320\nfile 2000000000\nactive_file 1000\ninactive_file " + inactive + "\nslab 4096\n"
}

func statV1(inactive string) string {
	return "cache 900000000\ninactive_file 5\ntotal_cache 900000000\ntotal_inactive_file " + inactive + "\n"
}

func TestLinuxMemory(t *testing.T) {
	const unlimitedV1 = "9223372036854771712\n"
	const host = 8_000_000 << 10
	v2 := func(limit, usage, stat string) map[string]string {
		return map[string]string{procMeminfo: meminfo, v2Limit: limit, v2Usage: usage, v2Stat: stat}
	}
	v1 := func(limit, usage, stat string) map[string]string {
		return map[string]string{procMeminfo: meminfo, v1Limit: limit, v1Usage: usage, v1Stat: stat}
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  uint64
	}{
		"aucun fichier":       {nil, math.MaxUint64},
		"machine sans limite": {map[string]string{procMeminfo: meminfo}, host},
		"v2, conteneur neuf":  {v2("2147483648\n", "147483648\n", statV2("0")), 2_000_000_000},
		// Il a lu beaucoup de fichiers : leur cache remplit presque la limite.
		"v2, conteneur ancien":             {v2("2147483648\n", "2140000000\n", statV2("1900000000")), 1_907_483_648},
		"v2, cache plus grand que l'usage": {v2("1000\n", "400\n", statV2("5000")), 1000},
		"v2, dépassé":                      {v2("1000\n", "1400\n", statV2("100")), 0},
		"v2, sans limite":                  {v2("max\n", "147483648\n", statV2("0")), host},
		"v2, limite très haute":            {v2("99999999999999\n", "1\n", statV2("0")), host},
		"v2, sans meminfo":                 {map[string]string{v2Limit: "1000\n", v2Usage: "400\n", v2Stat: statV2("100")}, 700},
		"v2, usage absent":                 {v2("1000\n", "", statV2("0")), host},
		"v2, stat absent":                  {v2("1000\n", "400\n", ""), host},
		"v2, stat sans la ligne":           {v2("1000\n", "400\n", "anon 1\ntotal_inactive_file 5\n"), host},
		"v2, stat illisible":               {v2("1000\n", "400\n", statV2("beaucoup")), host},
		"v2, textes inattendus":            {v2("-1\n", "x\n", "inactive_file\n"), host},
		"v1, conteneur neuf":               {v1("1073741824\n", "73741824\n", statV1("0")), 1_000_000_000},
		"v1, conteneur ancien":             {v1("1073741824\n", "1073741824\n", statV1("800000000")), 800_000_000},
		"v1, sans limite":                  {v1(unlimitedV1, "73741824\n", statV1("0")), host},
		"v1, stat sans la ligne":           {v1("1000\n", "400\n", "inactive_file 5\n"), host},
		"meminfo illisible":                {map[string]string{procMeminfo: "MemAvailable: beaucoup\nMemAvailable:\n"}, math.MaxUint64},
		"noyau sans estimation":            {map[string]string{procMeminfo: "MemTotal: 16316412 kB\n"}, math.MaxUint64},
	} {
		read := func(path string) string { return c.files[path] }
		if got := linuxMemory(read); got != c.want {
			t.Errorf("%s : %d, attendu %d", name, got, c.want)
		}
	}
}
