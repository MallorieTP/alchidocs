package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChoixOCR(t *testing.T) {
	dir, user := t.TempDir(), t.TempDir()
	c := Default(dir)
	if c.OCR {
		t.Fatal("lecture active par défaut")
	}
	for _, v := range []bool{true, false} {
		c.OCR = v
		save(t, dir, user, c, "ocr = "+map[bool]string{true: "oui", false: "non"}[v]+"\r\n")
		got, err := Load(dir, user)
		if err != nil || got.OCR != v {
			t.Fatal(got, err)
		}
	}
	if err := os.WriteFile(filepath.Join(user, fileName), []byte("ocr = yes"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, user); err == nil {
		t.Fatal("valeur inconnue acceptée")
	}
}
