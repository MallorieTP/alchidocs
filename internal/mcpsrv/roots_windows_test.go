package mcpsrv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// redirect fait de link un autre nom du dossier target : une jonction, qui ne demande
// aucun droit particulier.
func redirect(t *testing.T, target, link string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("%v : %s", err, out)
	}
	t.Cleanup(func() { os.Remove(link) }) // la jonction seule, pas son contenu
}

func TestCheminsDeWindows(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Scans")
	a := filepath.Join(root, "a.jpg")
	put(t, "petit.jpg", a)
	redirect(t, t.TempDir(), filepath.Join(root, "passage"))
	for name, roots := range map[string][]string{"avec racine": {root}} {
		t.Run(name, func(t *testing.T) {
			cs := connect(t, roots...)
			for want, args := range map[string]map[string]any{
				"sans « \\\\?\\ »":                          {"in": `\\?\` + root},
				"sans « \\\\.\\ »":                          {"in": root, "report": `\\.\NUL`},
				"sans « \\??\\ »":                           {"in": root, "done": `\??\` + root},
				"sans « \\\\?\\ ». ":                        {"in": root, "out": `//?/` + root + `/PDF`},
				"après la lettre du lecteur":                {"in": root, "report": filepath.Join(root, "sous", "s.txt:flux.csv")},
				outsideText + root + `\passage. »`:          {"in": root, "done": filepath.Join(root, "passage.")}, // Windows ignore ce point final
				outsideText + root + `\passage \x`:          {"in": root, "done": filepath.Join(root, "passage ", "x")},
				outsideText + `\\hote.invalid\partage`:      {"in": `\\hote.invalid\partage`},
				outsideText + `\\hote.invalid\partage\PDF`:  {"in": root, "out": `\\hote.invalid\partage\PDF`},
				outsideText + `//hote.invalid/partage/s.cs`: {"in": root, "report": `//hote.invalid/partage/s.csv`},
			} {
				refused(t, cs, "convert_folder", args, strings.TrimRight(want, " "))
			}
			refused(t, cs, "convert_files", map[string]any{"files": []string{`\\hote.invalid\partage\a.jpg`}}, outsideText)
		})
	}
	if !exists(a) || exists(filepath.Join(root, "PDF")) {
		t.Error("rien ne devait être fait")
	}

	// La casse ne compte pas.
	r, _ := converted(t, connect(t, strings.ToUpper(root)), "convert_folder", map[string]any{"in": strings.ToLower(root)})
	if len(r.Made) != 1 {
		t.Errorf("résultat %+v", r)
	}
}

// Un chemin réseau est refusé d'après son texte : contacter un hôte absent prendrait
// des secondes, et lui enverrait l'empreinte du mot de passe.
func TestReseauRefuseSansContact(t *testing.T) {
	start := time.Now()
	for range 200 {
		_, read := allowed{}.source(`\\192.0.2.1\partage\a.jpg`)
		_, inRoot := allowed{`C:\Scans`}.source(`\\192.0.2.1\partage\a.jpg`)
		_, written := allowed{}.destination(`\\192.0.2.1\partage`, `C:\Scans`)
		if read == nil || inRoot == nil || written == nil {
			t.Fatal("chemin réseau accepté")
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("refus en %v : un hôte a été contacté", d)
	}
}

// Le moteur connaît les racines : un dossier de rangement placé dessous, même à côté de
// l'entrée, est tenu pendant l'appel. S'il ne peut pas l'être, rien n'est fait.
func TestRacineConnueDuMoteur(t *testing.T) {
	const everyone = "*S-1-1-0"
	root := t.TempDir()
	in, done := filepath.Join(root, "entree"), filepath.Join(root, "Traités")
	a := filepath.Join(in, "a.jpg")
	put(t, "petit.jpg", a)
	if err := os.Mkdir(done, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("icacls", done, "/deny", everyone+":(WD)").CombinedOutput(); err != nil {
		t.Skipf("%v : %s", err, out)
	}
	t.Cleanup(func() { exec.Command("icacls", done, "/remove:d", everyone).Run() })
	cs := connect(t, root)
	for name, args := range map[string]map[string]any{
		"convert_folder": {"in": in, "out": filepath.Join(root, "PDF"), "done": done},
		"convert_files":  {"files": []string{a}, "out": filepath.Join(root, "PDF"), "done": done},
	} {
		refused(t, cs, name, args, "Impossible d'écrire dans le dossier : "+done)
	}
	if !exists(a) {
		t.Error("original déplacé")
	}
}
