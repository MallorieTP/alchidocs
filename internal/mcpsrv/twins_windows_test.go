package mcpsrv

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// lookalikes : un nom de dossier, et un voisin que Go replie sur lui, mais pas le disque.
var lookalikes = []struct{ name, root, twin string }{
	{"s long", "Scans", "\u017fcans"},
	{"signe kelvin", "Stock", "Stoc\u212a"},
	{"I pointé", "Clients", "Cl\u0130ents"},
}

// Un dossier au nom presque pareil n'est ni lu ni écrit, qu'il soit la racine ou un
// dossier au-dessus d'elle, qu'il existe déjà ou non, et quel que soit le paramètre.
func TestDossierSosie(t *testing.T) {
	for _, l := range lookalikes {
		for _, below := range []string{"", "Scans"} { // le sosie est la racine, ou son parent
			for _, present := range []bool{false, true} {
				for _, withRoot := range []bool{true, false} {
					t.Run(fmt.Sprintf("%s, dessous %q, présent %v, racine %v", l.name, below, present, withRoot), func(t *testing.T) {
						base := t.TempDir()
						root, twin := filepath.Join(base, l.root, below), filepath.Join(base, l.twin, below)
						put(t, "petit.jpg", filepath.Join(root, "a.jpg"))
						put(t, "casse.jpg", filepath.Join(root, "b.jpg"))
						if present {
							put(t, "petit.jpg", filepath.Join(twin, "secret.jpg"))
						}
						before := tree(t, base)
						cs, args := connect(t), map[string][]string{"out": {"", "PDF"}, "report": {"s.csv", `x\s.csv`}}
						if withRoot {
							cs = connect(t, root)
							args["done"], args["errors"] = []string{"", "Faits"}, []string{"", "Rates"}
							refused(t, cs, "convert_folder", map[string]any{"in": twin}, outsideText)
							refused(t, cs, "convert_folder", map[string]any{"in": filepath.Join(twin, "x")}, outsideText)
							refused(t, cs, "convert_files", map[string]any{"files": []string{filepath.Join(twin, "secret.jpg")}, "out": filepath.Join(root, "PDF")}, outsideText)
						}
						for param, ends := range args {
							for _, end := range ends {
								path := filepath.Join(twin, end)
								refused(t, cs, "convert_folder", map[string]any{"in": root, param: path}, outsideText)
								refused(t, cs, "convert_files", map[string]any{"files": []string{filepath.Join(root, "a.jpg")}, param: path}, outsideText)
							}
						}
						if after := tree(t, base); !slices.Equal(after, before) {
							t.Errorf("avant %q, après %q", before, after)
						}
					})
				}
			}
		}
	}
}

// Deux dossiers sosies ne font pas un seul dossier : sans racine, un appel n'en lit qu'un.
func TestFichiersDeDossiersSosies(t *testing.T) {
	base := t.TempDir()
	a, b := filepath.Join(base, "Stock", "a.jpg"), filepath.Join(base, "Stoc\u212a", "b.jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	refused(t, connect(t, base), "convert_files", map[string]any{"files": []string{a, b}}, "Les fichiers sont dans plusieurs dossiers")
}

// Dans un dossier qui distingue les majuscules, « scans » n'est pas « Scans ».
func TestRacineSensibleALaCasse(t *testing.T) {
	base := t.TempDir()
	distinguishCase(t, base)
	root := filepath.Join(base, "Scans")
	put(t, "petit.jpg", filepath.Join(root, "a.jpg"))
	cs := connect(t, root)
	done := filepath.Join(base, "scans", "Faits")
	refused(t, cs, "convert_folder", map[string]any{"in": root, "done": done}, outsideText)
	put(t, "petit.jpg", filepath.Join(base, "scans", "secret.jpg"))
	refused(t, cs, "convert_folder", map[string]any{"in": root, "done": done}, outsideText)
	refused(t, cs, "convert_folder", map[string]any{"in": filepath.Join(base, "scans")}, outsideText)
}

// distinguishCase demande à Windows de distinguer les majuscules dans un dossier vide.
// L'essai est passé si Windows refuse.
func distinguishCase(t *testing.T, dir string) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	flags := uint32(1) // FILE_CS_FLAG_CASE_SENSITIVE_DIR
	var status windows.IO_STATUS_BLOCK
	if err := windows.NtSetInformationFile(h, &status, (*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)), windows.FileCaseSensitiveInformation); err != nil {
		t.Skipf("dossier sensible à la casse refusé : %v", err)
	}
}

// Le moteur reçoit un chemin écrit comme la racine, jamais l'écriture de l'assistant.
func TestCheminRecompose(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Scans")
	put(t, "petit.jpg", filepath.Join(root, "Sous", "a.jpg"))
	lower := strings.ToLower(root)
	r, _ := converted(t, connect(t, root), "convert_folder", map[string]any{"in": lower + `\Sous`, "out": lower + `\PDF`})
	if len(r.Made) != 1 || r.Made[0].PDF != filepath.Join(root, "PDF", "a.pdf") || r.Made[0].Sources[0] != filepath.Join(root, "Sous", "a.jpg") {
		t.Errorf("résultat %+v", r)
	}
}

// La racine d'un partage, écrite de toutes les façons : toujours une réponse, et sans
// contacter le serveur, qui n'existe pas (cela prendrait des secondes).
func TestRacineDePartage(t *testing.T) {
	const root = `\\192.0.2.1\skis`
	start := time.Now()
	for _, share := range []string{"\\\\192.0.2.1\\\u017fkis", `\\192.0.2.2\skis`, "\\\\192.0.2.1\\ski\u017f", "//192.0.2.1/\u017fkis", "\\\\192.0.2.1\\s\u212ais", "\\\\192.0.2.1\\sk\u0130s"} {
		for _, end := range []string{"", `\`, `\.`, `\x\..`, `\..`, `\x`, `/`} {
			if soon(t, share+end, func() bool { _, ok := within(root, share+end); return ok }) {
				t.Errorf("%s%s accepté", share, end)
			}
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("refus en %v : un hôte a été contacté", d)
	}
}

// Une racine de lecteur reste possible. Le dossier courant du lecteur n'y change rien.
func TestRacineDeLecteur(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	drive := filepath.VolumeName(dir) + `\`
	for path, want := range map[string]string{
		drive:                     drive,
		strings.ToLower(drive):    drive,
		dir:                       dir,
		filepath.Join(dir, "x"):   filepath.Join(dir, "x"),
		filepath.Join(dir, "NUL"): "",
	} {
		var got string
		ok := soon(t, path, func() (ok bool) { got, ok = within(drive, path); return })
		if got != want || ok != (want != "") {
			t.Errorf("%s : %q, %v", path, got, ok)
		}
	}
	if err := CheckRoot(drive); err == nil {
		t.Error("le lecteur entier doit être refusé comme racine MCP")
	}
}
