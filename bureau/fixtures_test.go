package main

import (
	"strings"
	"testing"
)

func wordParts(text string) [][2]string {
	parts := officeFixture()
	parts[2][1] = strings.Replace(parts[2][1], "<document ", `<document xmlns:r="`+strings.TrimSuffix(docRel, "/")+`" `, 1)
	parts[2][1] = strings.Replace(parts[2][1], "FICTIF", text, 1)
	return parts
}
func wordDocument(t *testing.T, text string) []byte {
	return zipData(t, wordParts(text))
}
