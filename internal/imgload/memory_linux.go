package imgload

import "os"

func availableMemory() uint64 {
	return linuxMemory(func(path string) string {
		data, _ := os.ReadFile(path)
		return string(data)
	})
}
