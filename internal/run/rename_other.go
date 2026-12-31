//go:build !windows && !linux

package run

func renameExclusive(string, string) error { return errNoExclusive }
