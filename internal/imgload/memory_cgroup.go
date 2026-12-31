package imgload

import (
	"math"
	"strconv"
	"strings"
)

// Mémoire disponible sous Linux. Ce fichier est compilé partout pour être essayé
// partout ; seule la lecture des fichiers est propre à Linux.

const (
	procMeminfo = "/proc/meminfo"

	// Limite, occupation et détail de la mémoire du conteneur : cgroup v2, puis v1.
	v2Limit = "/sys/fs/cgroup/memory.max"
	v2Usage = "/sys/fs/cgroup/memory.current"
	v2Stat  = "/sys/fs/cgroup/memory.stat"
	v1Limit = "/sys/fs/cgroup/memory/memory.limit_in_bytes"
	v1Usage = "/sys/fs/cgroup/memory/memory.usage_in_bytes"
	v1Stat  = "/sys/fs/cgroup/memory/memory.stat"
)

// linuxMemory rend la plus petite des réserves connues : celle de la machine et
// celle du conteneur. read rend le contenu d'un fichier, vide s'il manque ; sans
// aucun fichier, rien n'est limité.
func linuxMemory(read func(path string) string) uint64 {
	return min(meminfoAvailable(read(procMeminfo)),
		cgroupFree(read(v2Limit), read(v2Usage), statValue(read(v2Stat), "inactive_file")),
		cgroupFree(read(v1Limit), read(v1Usage), statValue(read(v1Stat), "total_inactive_file")))
}

// meminfoAvailable lit la ligne « MemAvailable: 8000000 kB ».
func meminfoAvailable(text string) uint64 {
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "MemAvailable:" {
			continue
		}
		if kb, err := strconv.ParseUint(fields[1], 10, 54); err == nil {
			return kb << 10
		}
	}
	return math.MaxUint64
}

// cgroupFree rend la limite moins l'occupation, sans compter cache : les fichiers
// lus que Linux garde en mémoire et rend dès qu'on en a besoin. Sinon, un conteneur
// qui a traité beaucoup de fichiers paraîtrait plein. « max » (v2), un fichier
// absent ou un texte inattendu : cette source ne limite rien.
func cgroupFree(limit, usage, cache string) uint64 {
	most, errLimit := parseBytes(limit)
	used, errUsage := parseBytes(usage)
	cached, errCache := parseBytes(cache)
	if errLimit != nil || errUsage != nil || errCache != nil {
		return math.MaxUint64
	}
	used -= min(cached, used)
	return most - min(used, most)
}

func parseBytes(text string) (uint64, error) {
	return strconv.ParseUint(strings.TrimSpace(text), 10, 64)
}

// statValue rend la valeur d'une ligne « nom valeur » de memory.stat, vide si elle
// manque.
func statValue(text, name string) string {
	for line := range strings.Lines(text) {
		if fields := strings.Fields(line); len(fields) == 2 && fields[0] == name {
			return fields[1]
		}
	}
	return ""
}
