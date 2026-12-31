package run

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"alchidocs/internal/linktest"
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

// Une jonction dans l'entrée est ignorée comme un dossier ; un lien physique est un
// fichier comme un autre.
func TestExecuteJonctionEtLienPhysique(t *testing.T) {
	in, o := dirs(t)
	_, photo := secrets(t)
	before := sum(t, photo)
	redirect(t, filepath.Dir(photo), filepath.Join(in, "jonction.jpg"))
	if err := os.Link(photo, filepath.Join(in, "a.jpg")); err != nil {
		t.Skip(err)
	}

	res := execute(t, o)

	if len(res.Made) != 1 || len(res.Skipped) != 0 {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, in, "jonction.jpg")
	wantNames(t, o.Done, "a.jpg")
	if sum(t, photo) != before {
		t.Error("le premier nom a changé")
	}
}

// Un flux caché derrière un fichier existant n'est pas un journal ni un suivi.
func TestFluxSecondaireRefuse(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	host := filepath.Join(filepath.Dir(in), "hote.txt")
	write(t, host, []byte("x"))
	for want, change := range map[string]func(*Options){
		"Le fichier de suivi ne peut pas contenir « : » après la lettre du lecteur : " + host + ":flux.csv": func(o *Options) { o.Report = host + ":flux.csv" },
		"Le journal ne peut pas contenir « : » après la lettre du lecteur : " + host + ":flux.txt":          func(o *Options) { o.Log = host + ":flux.txt" },
	} {
		bad := o
		change(&bad)
		if _, err := Execute(context.Background(), bad); err == nil || err.Error() != want {
			t.Errorf("erreur %v, attendu %q", err, want)
		}
	}
	wantNames(t, in, "a.jpg")
}

// Pendant tout le lancement, personne ne peut remplacer le dossier des originaux, un
// dossier de rangement, celui du suivi, ni un dossier au-dessus, par une jonction : les
// originaux, ou leurs noms, sortiraient des dossiers permis. Un dossier vide n'a pas besoin
// d'être renommé pour en devenir une ; celui du suivi se vide en effaçant le suivi.
func TestDossiersTenus(t *testing.T) {
	for name, launch := range map[string]func(Options) error{
		"Execute": func(o Options) error { _, err := Execute(context.Background(), o); return err },
		"SetAside": func(o Options) error {
			_, err := SetAside(o, []string{filepath.Join(o.In[0], "a.docx")}, "raison")
			return err
		},
	} {
		in, o := dirs(t)
		elsewhere := t.TempDir()
		o.Out, o.Done, o.Errors = filepath.Join(in, "PDF"), filepath.Join(in, "Rangement", "Traités"), filepath.Join(in, "Erreurs")
		put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
		write(t, filepath.Join(in, "a.docx"), []byte("x"))
		o.Report = filepath.Join(in, "Suivi", "2026", "suivi.csv")
		mkdir(t, filepath.Dir(o.Report))
		write(t, o.Report, []byte("ancien suivi"))
		held := []string{in, o.Errors, filepath.Dir(o.Report), filepath.Dir(filepath.Dir(o.Report))}
		if name == "Execute" {
			held = append(held, o.Out, o.Done, filepath.Dir(o.Done))
		}
		tried := 0
		old := rename
		rename = func(src, dst string) error {
			os.Remove(o.Report)
			for _, dir := range held {
				tried++
				if linktest.InPlace(dir, elsewhere) == nil || swap(t, elsewhere, dir) {
					t.Errorf("%s : %s échangé pendant le lancement", name, filepath.Base(dir))
				}
			}
			return old(src, dst)
		}
		err := launch(o)
		rename = old
		if err != nil || tried == 0 {
			t.Errorf("%s : %v, %d essais", name, err, tried)
		}
		wantNames(t, elsewhere)
		wantNames(t, o.Errors, "a.docx")
		wantNames(t, filepath.Dir(o.Report), "suivi.csv")
		// Le lancement fini, les dossiers sont rendus.
		for _, dir := range held {
			if err := os.Rename(dir, dir+"2"); err != nil {
				t.Errorf("%s : %v", name, err)
			}
			os.Rename(dir+"2", dir)
		}
		if name == "Execute" { // rien de caché ne reste non plus
			wantNames(t, in, "PDF", "Rangement", "Erreurs", "Suivi")
			wantNames(t, o.Done, "a.jpg")
			wantNames(t, o.Out, "a.pdf")
		}
	}
}

// Le dossier des originaux, même vidé, ne peut pas devenir pendant le lancement un autre nom
// d'un dossier qui a des fichiers du même nom : ils seraient lus, et retirés de là.
func TestEntreeTenue(t *testing.T) {
	in, o := dirs(t)
	elsewhere := t.TempDir()
	for _, name := range []string{"a.jpg", "b.jpg"} {
		put(t, "petit.jpg", filepath.Join(in, name))
		put(t, "photo.jpg", filepath.Join(elsewhere, name))
	}
	o.Progress = func(done, _ int) {
		if done != 1 {
			return
		}
		os.Remove(filepath.Join(in, "b.jpg"))
		if linktest.InPlace(in, elsewhere) == nil || swap(t, elsewhere, in) {
			t.Error("échangée pendant le lancement")
		}
	}
	res := execute(t, o)
	wantNames(t, elsewhere, "a.jpg", "b.jpg")
	wantNames(t, o.Done, "a.jpg")
	wantNames(t, in)
	if got := reasons(res); len(got) != 1 || got["b.jpg"] != unavailable {
		t.Errorf("laissés de côté : %v", got)
	}
}

// Un dossier désigné peut être une jonction, même placée dans un autre dossier désigné :
// tout est converti, et chaque original rangé une seule fois.
func TestJonctionDesignee(t *testing.T) {
	for name, files := range map[string]bool{"dossiers": false, "fichiers": true} {
		in, o := dirs(t)
		elsewhere := t.TempDir()
		client := filepath.Join(in, "Client")
		put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
		put(t, "petit.jpg", filepath.Join(elsewhere, "b.jpg"))
		redirect(t, elsewhere, client)
		o.In = []string{in, client}
		if files {
			o.In = []string{filepath.Join(in, "a.jpg"), filepath.Join(client, "b.jpg")}
		}
		res, err := Execute(context.Background(), o)
		if err != nil || len(res.Made) != 2 || len(res.Skipped)+len(res.Warnings) != 0 {
			t.Errorf("%s : %+v, %v", name, res, err)
		}
		wantNames(t, o.Done, "a.jpg", "b.jpg")
		wantNames(t, in, "Client")
		wantNames(t, elsewhere)
	}
}

// Un dossier désigné est échangé contre une jonction entre la liste et le moment où il est
// tenu : refusé, qu'il soit désigné seul, avant ou après le dossier qui le contient.
func TestDossierDesigneEchange(t *testing.T) {
	for name, order := range map[string][]string{"seul": {"Client"}, "avant": {"Client", ""}, "après": {"", "Client"}} {
		in, o := dirs(t)
		elsewhere := t.TempDir()
		client := filepath.Join(in, "Client")
		put(t, "petit.jpg", filepath.Join(client, "b.jpg"))
		put(t, "petit.jpg", filepath.Join(elsewhere, "b.jpg"))
		o.In = nil
		for _, dir := range order {
			o.In = append(o.In, filepath.Join(in, dir))
		}
		o.Skip = func(string, fs.FileInfo) bool {
			if err := os.Rename(client, client+" avant"); err != nil {
				t.Fatal(err)
			}
			redirect(t, elsewhere, client)
			return false
		}
		_, err := Execute(context.Background(), o)
		if want := "Ce dossier a été remplacé pendant le lancement : " + client; err == nil || err.Error() != want {
			t.Errorf("%s : erreur %v, attendu %q", name, err, want)
		}
		wantNames(t, elsewhere, "b.jpg")
		wantNames(t, client+" avant", "b.jpg")
	}
}

// Une jonction prend la place du dossier des originaux le temps de créer le fichier qui le
// tient, puis s'en va : ce fichier est ailleurs, et le dossier n'est pas tenu.
func TestEntreeBascule(t *testing.T) {
	in, o := dirs(t)
	elsewhere := t.TempDir()
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	o.Skip = func(string, fs.FileInfo) bool {
		if err := os.Rename(in, in+" avant"); err != nil {
			t.Fatal(err)
		}
		redirect(t, elsewhere, in)
		return false
	}
	o.Check = func() error { os.Remove(in); return os.Rename(in+" avant", in) }
	_, err := Execute(context.Background(), o)
	if want := "Ce dossier a été remplacé pendant le lancement : " + in; err == nil || err.Error() != want {
		t.Errorf("erreur %v, attendu %q", err, want)
	}
	wantNames(t, elsewhere)
	wantNames(t, in, "a.jpg")
}

// Le déposant tient déjà le dossier, avec le droit de le renommer : il ne le peut plus
// pendant le lancement.
func TestDossierDejaOuvertAilleurs(t *testing.T) {
	for name, share := range map[string]uint32{"partagé": windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE, "exclusif": 0} {
		in, o := dirs(t)
		elsewhere := t.TempDir()
		o.Out, o.Done, o.Errors = filepath.Join(in, "PDF"), filepath.Join(in, "Traités"), filepath.Join(in, "Erreurs")
		put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
		mkdir(t, o.Done)
		h := openDir(t, o.Done, share)
		o.Progress = func(done, _ int) {
			if done == 0 && renameByHandle(h, o.Done+" avant") == nil {
				t.Errorf("%s : échangé pendant le lancement", name)
				redirect(t, elsewhere, o.Done)
			}
		}
		_, err := Execute(context.Background(), o)
		windows.CloseHandle(h)
		if err != nil {
			t.Errorf("%s : %v", name, err)
		}
		wantNames(t, elsewhere)
		if share == 0 { // rien ne peut y être rangé : l'original reste où il est
			wantNames(t, in, "PDF", "Traités", "Erreurs", "a.jpg")
		} else {
			wantNames(t, o.Done, "a.jpg")
		}
	}
}

// openDir ouvre un dossier avec le droit de le renommer.
func openDir(t *testing.T, dir string, share uint32) windows.Handle {
	t.Helper()
	p, _ := windows.UTF16PtrFromString(dir)
	h, err := windows.CreateFile(p, windows.DELETE|windows.SYNCHRONIZE, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func renameByHandle(h windows.Handle, to string) error {
	name, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	var info struct { // FILE_RENAME_INFO
		replace uint32
		root    windows.Handle
		size    uint32
		name    [400]uint16
	}
	info.size = uint32(2 * (len(name) - 1))
	copy(info.name[:], name)
	return windows.SetFileInformationByHandle(h, windows.FileRenameInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
}

// denyCreate retire le droit de créer un fichier dans un dossier.
func denyCreate(t *testing.T, dir string) {
	t.Helper()
	const everyone = "*S-1-1-0"
	if out, err := exec.Command("icacls", dir, "/deny", everyone+":(WD)").CombinedOutput(); err != nil {
		t.Skipf("%v : %s", err, out)
	}
	t.Cleanup(func() { exec.Command("icacls", dir, "/remove:d", everyone).Run() })
}

// Un dossier où rien ne peut être créé. Celui des originaux est tenu ouvert, faute de
// mieux, et le lancement est refusé si un autre programme peut le renommer. Un dossier de
// rangement placé dessous est refusé : il pourrait devenir une jonction en route.
func TestDossierSansDroitDeCreer(t *testing.T) {
	in, o := dirs(t)
	o.Done, o.Errors = "", ""
	o.In = []string{filepath.Join(in, "a.jpg")}
	put(t, "petit.jpg", o.In[0])
	denyCreate(t, in)
	h := openDir(t, in, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
	_, err := Execute(context.Background(), o)
	windows.CloseHandle(h)
	if want := "Un autre programme retient ce dossier : fermez-le, puis recommencez (" + in + ")."; err == nil || err.Error() != want {
		t.Errorf("entrée retenue : %v, attendu %q", err, want)
	}
	wantNames(t, o.Out)
	if res := execute(t, o); len(res.Made) != 1 || len(res.Warnings) != 0 {
		t.Errorf("entrée protégée : %+v", res)
	}

	in, o = dirs(t)
	o.Errors = filepath.Join(in, "Erreurs")
	mkdir(t, o.Errors)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	denyCreate(t, o.Errors)
	if _, err := Execute(context.Background(), o); err == nil || err.Error() != "Impossible d'écrire dans le dossier : "+o.Errors {
		t.Errorf("« Erreurs » protégé : %v", err)
	}
	wantNames(t, in, "a.jpg", "Erreurs")
}

// Sous une racine permise, un dossier de rangement à côté de l'entrée n'est pas non plus
// détourné par une jonction posée et retirée au bon moment, que Check ne verrait pas.
func TestRacineBascule(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	in := filepath.Join(root, "Scans")
	o := Options{In: []string{in}, Out: filepath.Join(root, "PDF"), Done: filepath.Join(root, "Traités"), Report: filepath.Join(root, "Suivi", "suivi.csv"), Group: true, Roots: []string{root}}
	mkdir(t, in)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	for _, dir := range []string{o.Done, filepath.Dir(o.Report)} {
		o.Skip = func(string, fs.FileInfo) bool { os.Remove(dir); redirect(t, elsewhere, dir); return false }
		o.Check = func() error { os.Remove(dir); mkdir(t, dir); return nil }
		o.Progress = func(done, _ int) {
			if done == 0 {
				linktest.InPlace(dir, elsewhere)
			}
		}
		_, err := Execute(context.Background(), o)
		if want := "Ce dossier a été remplacé pendant le lancement : " + dir; err == nil || err.Error() != want && err.Error() != "Impossible de créer le dossier : "+dir {
			t.Errorf("erreur %v, attendu %q (ou refus avant création)", err, want)
		}
		wantNames(t, elsewhere)
		wantNames(t, in, "a.jpg")
		os.Remove(dir)
	}
	o.Skip, o.Check, o.Progress = nil, nil, nil
	if res := execute(t, o); len(res.Made) != 1 || len(res.Warnings) != 0 {
		t.Errorf("sans jonction : %+v", res)
	}
	wantNames(t, filepath.Dir(o.Report), "suivi.csv")

	// L'entrée elle-même, échangée avant la liste : sous une racine, elle ne peut pas être un lien.
	os.Remove(in)
	put(t, "petit.jpg", filepath.Join(elsewhere, "b.jpg"))
	redirect(t, elsewhere, in)
	_, err := Execute(context.Background(), o)
	if want := "Ce dossier a été remplacé pendant le lancement : " + in; err == nil || err.Error() != want && err.Error() != "Impossible de créer le dossier : "+in {
		t.Errorf("entrée échangée : erreur %v, attendu %q (ou refus avant création)", err, want)
	}
	wantNames(t, elsewhere, "b.jpg")
}

// Une jonction posée le temps de créer le fichier qui tient le dossier, puis retirée : ce
// fichier est ailleurs, et ne tient rien.
func TestInPlace(t *testing.T) {
	in, elsewhere := t.TempDir(), t.TempDir()
	dest := filepath.Join(in, "Rangement", "Traités")
	mkdir(t, dest)
	for _, inside := range []bool{true, false} {
		if !inside {
			os.Remove(dest)
			redirect(t, elsewhere, dest)
		}
		f, err := pin(dest)
		if err != nil {
			t.Fatal(err)
		}
		if name := filepath.Base(f.Name()); !strings.HasPrefix(name, ".alchidocs-") || !strings.HasSuffix(name, ".tenu.tmp") {
			t.Errorf("nom %s : OneDrive n'envoie pas les fichiers « .tmp »", name)
		}
		if !inside {
			os.Remove(dest)
			mkdir(t, dest)
		}
		for _, base := range []string{in, strings.ToUpper(in)} {
			if got := inPlace(f, base, nil); got != inside {
				t.Errorf("posé sur place %v : inPlace(%s) = %v", inside, base, got)
			}
		}
		f.Close()
	}
	wantNames(t, elsewhere)
}
