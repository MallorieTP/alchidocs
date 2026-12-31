package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalSafetyPrecheckBeforeCreation(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	denied := errors.New("racine refusée")
	o.PreCheck = func() error { return denied }
	if _, err := Execute(context.Background(), o); !errors.Is(err, denied) {
		t.Fatalf("refus attendu : %v", err)
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal("sortie créée avant validation")
	}
}

func TestLocalSafetyConfinedDirectoryCreation(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "allowed")
	if err := os.Mkdir(allowed, 0700); err != nil {
		t.Fatal(err)
	}
	o := Options{Roots: []string{allowed}}
	outside := filepath.Join(base, "outside", "new")
	if err := o.makeDirectory(outside); err == nil {
		t.Fatal("création hors racine acceptée")
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatal("création hors racine")
	}
	inside := filepath.Join(allowed, "new", "child")
	if err := o.makeDirectory(inside); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(inside); err != nil || !st.IsDir() {
		t.Fatal("dossier autorisé non créé")
	}
}
