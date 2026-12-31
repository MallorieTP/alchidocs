//go:build !windows && !linux

package main

const hardMemoryCap = 0

// capMemory : hors de Windows et de Linux, le plafond dur est celui du conteneur ou du service.
func capMemory(uint64) bool { return false }
