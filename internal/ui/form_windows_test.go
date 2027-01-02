package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"alchidocs/internal/cli"
	"alchidocs/internal/conversion"
)

var (
	procGetNextDlgTabItem = user32.NewProc("GetNextDlgTabItem")
	procGetWindow         = user32.NewProc("GetWindow")
	procIsWindowEnabled   = user32.NewProc("IsWindowEnabled")
)

const (
	gwHwndNext = 2
	gwChild    = 5
	wmKeyDown  = 0x0100
	vkReturn   = 0x0D
	vkEscape   = 0x1B
)

// La structure passée à Windows a la disposition de BROWSEINFOW en 64 bits.
func TestBrowseInfoTaille(t *testing.T) {
	if n := unsafe.Sizeof(browseInfo{}); unsafe.Sizeof(uintptr(0)) == 8 && n != 64 {
		t.Errorf("browseInfo : %d octets", n)
	}
}

func TestExisting(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.jpg")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		dir:                            dir,
		filepath.Join(dir, "PDF"):      dir,
		filepath.Join(dir, "a", "b"):   dir,
		file:                           dir,
		filepath.VolumeName(dir) + `\`: filepath.VolumeName(dir) + `\`,
	} {
		if got := existing(path); got != want {
			t.Errorf("%s donne %s, attendu %s", path, got, want)
		}
	}
}

func TestUsableFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.zip")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for path, ok := range map[string]bool{dir: true, file: false, filepath.Join(dir, "absent"): false, "": false} {
		if got, err := usableFolder(path); (err == nil) != ok || ok && got != path || !ok && got != "" {
			t.Errorf("%q : %q, %v", path, got, err)
		}
	}
}

// Le choix d'un dossier et le message sont remplacés : aucune fenêtre ne s'ouvre.
func TestChoixDossier(t *testing.T) {
	oldChoose, oldRefuse := choose, refuse
	t.Cleanup(func() { choose, refuse = oldChoose, oldRefuse })
	for name, c := range map[string]struct {
		dir     string
		err     error
		refused int
		want    string
	}{
		"choisi":       {`D:\Autre`, nil, 0, `D:\Autre`},
		"abandon":      {"", nil, 0, `C:\PDF`},
		"inutilisable": {"", errBadFolder, 1, `C:\PDF`},
	} {
		refused := 0
		choose = func(windows.HWND, string, string) (string, error) { return c.dir, c.err }
		refuse = func(windows.HWND) { refused++ }
		f := &formWindow{form: cli.Form{Out: `C:\PDF`}, check: func(cli.Form) (string, bool) { return "", true }, modes: nativeModes(conversion.Snapshot()), modeIndex: legacyModeIndex}
		f.rows[1].dir = &f.form.Out

		f.command(idChange + 1)

		if f.form.Out != c.want || refused != c.refused {
			t.Errorf("%s : %s, %d message(s)", name, f.form.Out, refused)
		}
	}
}

// Un chemin affiché tient dans son champ, avec sa racine et sa fin ; aucun caractère
// n'y inverse le sens d'écriture.
func TestShown(t *testing.T) {
	font := loadFont(96)
	defer font.release()
	const width = fieldWidth - fieldBorder
	if got := font.shown(`C:\PDF`, width); got != `C:\PDF` {
		t.Errorf("chemin court : %q", got)
	}
	long := `\\serveur\partage\` + strings.Repeat(`WWWWWWWW\`, 20) + "Traités\u202e"
	got := font.shown(long, width)
	if font.width(got) > width || !strings.HasPrefix(got, `\\serveur\partage\…\`) || !strings.HasSuffix(got, `WWWWWWWW\Traités?`) {
		t.Errorf("%q, %d pixels", got, font.width(got))
	}
}

// children rend les contrôles d'une fenêtre, dans l'ordre.
func children(hwnd windows.HWND) []windows.HWND {
	var all []windows.HWND
	c, _, _ := procGetWindow.Call(uintptr(hwnd), gwChild)
	for c != 0 {
		all = append(all, windows.HWND(c))
		c, _, _ = procGetWindow.Call(c, gwHwndNext)
	}
	return all
}

func enabled(hwnd windows.HWND) bool {
	r, _, _ := procIsWindowEnabled.Call(uintptr(hwnd))
	return r != 0
}

func post(hwnd windows.HWND, msg uint32, wParam uintptr) {
	procPostMessage.Call(uintptr(hwnd), uintptr(msg), wParam, 0)
}

// Ouvre vraiment la fenêtre de lancement, plusieurs fois, un instant à chaque
// fois. Aucun choix de dossier n'est ouvert.
func TestFenetreLancement(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_FENETRES") != "1" {
		t.Skip("ouvre une vraie fenêtre : mettez ALCHIDOCS_ESSAI_FENETRES=1 pour lancer cet essai")
	}
	initial := cli.Form{In: `C:\Été & co\NOTE à traiter`, Out: `C:\PDF`, Done: `C:\Traités`, Errors: `C:\Erreurs`, Group: true}
	check := func(f cli.Form) (string, bool) {
		return "Entrée : " + filepath.Base(f.In) + " & co", f.Out != f.In
	}
	open := func(t *testing.T, initial cli.Form) *formWindow {
		t.Helper()
		runtime.LockOSThread()
		t.Cleanup(runtime.UnlockOSThread)
		f, err := openForm(initial, check)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}

	t.Run("Fermer", func(t *testing.T) {
		f := open(t, initial)
		if got := windowText(f.hwnd); got != "Alchidocs" {
			t.Errorf("titre %q", got)
		}
		var texts []string
		for _, c := range children(f.hwnd) {
			if c == f.modeControl {
				continue
			}
			texts = append(texts, windowText(c))
		}
		if f.readMode() != legacyModeIndex || !f.legacySelected() {
			t.Fatal("mode initial non historique")
		}
		want := []string{
			"Conversion :", f.modes[0].note,
			"Fichiers à convertir :", `C:\Été & co\NOTE à traiter`, "Changer le dossier à convertir…",
			"PDF créés :", `C:\PDF`, "Changer le dossier des PDF…",
			"Originaux convertis :", `C:\Traités`, "Changer le dossier des originaux…",
			"Fichiers en erreur :", `C:\Erreurs`, "Changer le dossier des erreurs…",
			"Entrée : NOTE à traiter & co",
			"", // aucun dossier sur un autre ordinateur
			"Regrouper les fichiers du même nom en un seul PDF",
			"Rendre le texte cherchable (OCR) — à vérifier sur l’image",
			"Convertir", "Fermer",
		}
		if !slices.Equal(texts, want) {
			t.Errorf("contrôles %q, attendu %q", texts, want)
		}
		t.Logf("contrôles : %q", texts)

		var order []windows.HWND
		for range 13 {
			var last uintptr
			if len(order) > 0 {
				last = uintptr(order[len(order)-1])
			}
			next, _, _ := procGetNextDlgTabItem.Call(uintptr(f.hwnd), last, 0)
			order = append(order, windows.HWND(next))
		}
		if tab := []windows.HWND{f.modeControl, f.rows[0].field, f.rows[0].change, f.rows[1].field, f.rows[1].change, f.rows[2].field,
			f.rows[2].change, f.rows[3].field, f.rows[3].change, f.group, f.ocr, f.convert, f.close}; !slices.Equal(order, tab) {
			t.Errorf("ordre de Tab %v, attendu %v", order, tab)
		}

		f.setDir(&f.rows[0], `D:\Autre`)
		if a, b := windowText(f.rows[0].field), windowText(f.line); a != `D:\Autre` || b != "Entrée : Autre & co" || !enabled(f.convert) {
			t.Errorf("après changement : %q, %q", a, b)
		}
		post(f.hwnd, wmCommand, idClose)
		if chosen, proceed := f.run(); proceed || chosen.In != `D:\Autre` {
			t.Errorf("Fermer : %+v, %v", chosen, proceed)
		}
		if isWindow(f.convert) {
			t.Error("fenêtre encore ouverte")
		}
	})

	t.Run("Sens indisponibles, jamais de conversion historique détournée", func(t *testing.T) {
		f := open(t, initial)
		for i := 1; i < len(f.modes); i++ {
			procSendMessage.Call(uintptr(f.modeControl), cbSetCurSel, uintptr(i), 0)
			// Even before the notification, a forged IDOK cannot use the old allowed bit.
			f.command(idConvert)
			if f.ended {
				t.Fatal("conversion nouvelle acceptée")
			}
			formProc(f.hwnd, wmCommand, uintptr(idMode|cbnSelChange<<16), uintptr(f.modeControl))
			if i == excelModeIndex || i == wordModeIndex || i == odtModeIndex || i == odsModeIndex || i == pptxModeIndex || i == pngModeIndex || i == jpegModeIndex {
				if f.form.PPTX != (i == pptxModeIndex) || f.form.Image != f.modes[i].image {
					t.Fatal(i)
				}
				if f.form.Excel != (i == excelModeIndex || i == odsModeIndex) || f.form.Word != (i == wordModeIndex || i == odtModeIndex) || f.form.ODF != (i == odtModeIndex || i == odsModeIndex) || !enabled(f.convert) || !enabled(f.rows[0].change) || !enabled(f.rows[1].change) || enabled(f.rows[2].field) || enabled(f.rows[3].change) || enabled(f.group) || enabled(f.ocr) {
					t.Fatal("contrôles Excel ou Word")
				}
				continue
			}
			if f.allowed || enabled(f.convert) || enabled(f.rows[0].change) || enabled(f.group) || enabled(f.ocr) || !strings.Contains(windowText(f.modeNote), "Aucun fichier lu") {
				t.Fatalf("mode %d: refus incomplet", i)
			}
		}
		procSendMessage.Call(uintptr(f.modeControl), cbSetCurSel, uintptr(legacyModeIndex), 0)
		formProc(f.hwnd, wmCommand, uintptr(idMode|cbnSelChange<<16), uintptr(f.modeControl))
		if !f.allowed || !enabled(f.convert) || !enabled(f.rows[0].change) || !enabled(f.group) || !enabled(f.ocr) {
			t.Fatal("la restauration du mode historique a perdu les contrôles")
		}
		post(f.hwnd, wmCommand, idClose)
		if chosen, proceed := f.run(); proceed || chosen != initial {
			t.Fatal("fermer a changé le formulaire")
		}
	})
	t.Run("Convertir, sans regrouper", func(t *testing.T) {
		f := open(t, initial)
		post(f.ocr, 0x00F5, 0)
		post(f.group, 0x00F5, 0) // BM_CLICK
		post(f.convert, 0x00F5, 0)
		chosen, proceed := f.run()
		want := initial
		want.Group = false
		want.OCR = true
		if !proceed || chosen != want {
			t.Errorf("%+v, %v", chosen, proceed)
		}
	})

	// Touches frappées dans le premier champ. Fermer suit, pour ne jamais rester
	// ouvert.
	for name, c := range map[string]struct {
		key     uintptr
		out     string
		proceed bool
	}{
		"Entrée":                  {vkReturn, `C:\PDF`, true},
		"Entrée, Convertir grisé": {vkReturn, initial.In, false},
		"Échap":                   {vkEscape, `C:\PDF`, false},
	} {
		t.Run(name, func(t *testing.T) {
			form := initial
			form.Out = c.out
			f := open(t, form)
			if enabled(f.convert) != (c.out != initial.In) {
				t.Error("Convertir : mauvais état")
			}
			procSetFocus.Call(uintptr(f.rows[0].field))
			post(f.rows[0].field, wmKeyDown, c.key)
			post(f.hwnd, wmClose, 0)
			if chosen, proceed := f.run(); proceed != c.proceed || chosen != form {
				t.Errorf("%+v, %v", chosen, proceed)
			}
		})
	}

	t.Run("suivi, autre ordinateur, chemins longs", func(t *testing.T) {
		far := initial
		far.Done = `\\pirate.example\partage\` + strings.Repeat(`dossier\`, 20) + "Traités"
		far.Report = `C:\` + strings.Repeat(`dossier\`, 40) + "suivi.csv"
		f := open(t, far)
		if got := windowText(f.rows[2].field); !strings.HasPrefix(got, `\\pirate.example\partage\…\`) || !strings.HasSuffix(got, `\Traités`) {
			t.Errorf("Traités : %q", got)
		}
		var gotReport string
		for _, child := range children(f.hwnd) {
			label := windowText(child)
			if strings.HasPrefix(label, "Suivi : ") {
				gotReport = label
				break
			}
		}
		if !strings.HasPrefix(gotReport, `Suivi : C:\…\dossier`) || !strings.HasSuffix(gotReport, `\suivi.csv`) {
			t.Errorf("suivi : %q", gotReport)
		}
		if got := windowText(f.warnings); got != `Attention : « Traités » est sur un autre ordinateur (\\pirate.example\partage).` {
			t.Errorf("avertissement : %q", got)
		}
		height := func() int32 {
			var r rect
			procGetWindowRect.Call(uintptr(f.hwnd), uintptr(unsafe.Pointer(&r)))
			return r.bottom - r.top
		}
		tall := height()
		f.setDir(&f.rows[2], `C:\Traités`)
		if got := windowText(f.warnings); got != "" || height() >= tall || f.form.Done != `C:\Traités` {
			t.Errorf("après changement : %q, hauteur %d puis %d", got, tall, height())
		}
		post(f.hwnd, wmCommand, idClose)
		if chosen, _ := f.run(); chosen.Report != far.Report {
			t.Errorf("%+v", chosen)
		}
	})

	t.Run("fichiers déposés", func(t *testing.T) {
		dropped := initial
		dropped.In, dropped.Dropped = "3 fichiers déposés", true
		f := open(t, dropped)
		if windowText(f.rows[0].field) != "3 fichiers déposés" || enabled(f.rows[0].change) || !enabled(f.rows[1].change) {
			t.Error("la première ligne devait être figée, elle seule")
		}
		post(f.hwnd, wmClose, 0)
		f.run()
	})
}

func TestNativeInertModeDoesNotInspectOrCommit(t *testing.T) {
	oldChoose := choose
	t.Cleanup(func() { choose = oldChoose })
	choose = func(windows.HWND, string, string) (string, error) {
		t.Fatal("choix de dossier appelé hors mode historique")
		return "", nil
	}
	called := 0
	f := &formWindow{form: cli.Form{In: `C:\Source`, Out: `C:\PDF`}, check: func(cli.Form) (string, bool) { called++; return "prêt", true }, modes: nativeModes(conversion.Snapshot()), modeIndex: 1, allowed: true}
	f.rows[0].dir = &f.form.In
	for _, i := range []int{1, 4, 7, -1, 999} {
		f.modeIndex = i
		line, ok := f.evaluateForm()
		if ok || !strings.Contains(line, "indisponible") {
			t.Fatal(i, line, ok)
		}
		f.command(idConvert)
		f.command(idChange)
		f.setDir(&f.rows[0], `C:\Autre`)
		if f.ended || f.proceed || called != 0 || f.form.In != `C:\Source` {
			t.Fatal("une action nouvelle a touché l'ancien flux", i)
		}
	}
	f.modeIndex = legacyModeIndex
	if line, ok := f.evaluateForm(); !ok || line != "prêt" || called != 1 {
		t.Fatal("flux historique indisponible", line, ok, called)
	}
}

func TestExcelControlesNatifs(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initial := cli.Form{Excel: true, Dropped: true, In: "2 fichiers déposés", Report: "suivi.csv"}
	f, err := createForm(initial, func(c cli.Form) (string, bool) { return "2 PDF à lire.", c.Excel })
	if err != nil {
		t.Fatal(err)
	}
	defer f.destroy()
	if f.readMode() != excelModeIndex || !enabled(f.convert) || !enabled(f.rows[1].change) || windowText(f.rows[1].name) != "Classeurs créés :" || windowText(f.line) != "2 PDF à lire." {
		t.Fatal("sélection automatique")
	}
	for _, h := range []windows.HWND{f.rows[0].change, f.rows[2].field, f.rows[2].change, f.rows[3].field, f.rows[3].change, f.group, f.ocr, f.report} {
		if enabled(h) {
			t.Fatal("contrôle actif", windowText(h))
		}
	}
	// La sélection vient de changer, la notification n’est pas encore arrivée.
	procSendMessage.Call(uintptr(f.modeControl), cbSetCurSel, legacyModeIndex, 0)
	f.command(idConvert)
	if f.ended {
		t.Fatal("ancienne autorisation réutilisée")
	}
	f.update(false)
	if f.form.Excel || enabled(f.convert) || !enabled(f.group) || windowText(f.rows[1].name) != "PDF créés :" {
		t.Fatal("retour au mode images")
	}
}

func TestWordControlesNatifs(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initial := cli.Form{Word: true, Dropped: true, In: "1 fichier déposé", Report: "suivi.csv"}
	f, err := createForm(initial, func(c cli.Form) (string, bool) { return "1 PDF à lire.", c.Word != c.Excel })
	if err != nil {
		t.Fatal(err)
	}
	defer f.destroy()
	if f.readMode() != wordModeIndex || !enabled(f.convert) || !enabled(f.rows[1].change) || windowText(f.rows[1].name) != "Documents Word créés :" {
		t.Fatal("sélection Word")
	}
	for _, h := range []windows.HWND{f.rows[0].change, f.rows[2].field, f.rows[3].change, f.group, f.ocr, f.report} {
		if enabled(h) {
			t.Fatal("contrôle actif", windowText(h))
		}
	}
	procSendMessage.Call(uintptr(f.modeControl), cbSetCurSel, excelModeIndex, 0)
	f.command(idConvert)
	if f.ended {
		t.Fatal("ancienne sélection acceptée")
	}
	f.update(false)
	if !f.form.Excel || f.form.Word || !enabled(f.convert) {
		t.Fatal("passage à Excel")
	}
	procSendMessage.Call(uintptr(f.modeControl), cbSetCurSel, wordModeIndex, 0)
	f.update(false)
	if f.form.Excel || !f.form.Word || !enabled(f.convert) {
		t.Fatal("retour à Word")
	}
}

func TestChoixExcel(t *testing.T) {
	f := &formWindow{modes: nativeModes(conversion.Snapshot()), modeIndex: excelModeIndex, check: func(form cli.Form) (string, bool) { return "", form.Excel && !form.Bureau }}
	if _, ok := f.evaluateForm(); !ok || f.legacySelected() {
		t.Fatal("choix Excel")
	}
	for i := range f.rows {
		if f.canChange(&f.rows[i]) != (i < 2) {
			t.Fatal(i)
		}
	}
	f.form.Dropped = true
	if f.canChange(&f.rows[0]) || !f.canChange(&f.rows[1]) {
		t.Fatal("dépôt")
	}
	f.modeIndex = legacyModeIndex
	if _, ok := f.evaluateForm(); ok || f.form.Excel {
		t.Fatal("Excel encore actif")
	}
}

func TestExcelApresConvertir(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	old := choose
	defer func() { choose = old }()
	choose = func(windows.HWND, string, string) (string, error) { return "autre", nil }
	calls := 0
	f, err := createForm(cli.Form{Excel: true, In: "stock", Out: "classeurs"}, func(cli.Form) (string, bool) {
		calls++
		return "prêt", true
	})
	if err != nil {
		t.Fatal(err)
	}
	f.end(true)
	want, checks := f.form, calls
	procSendMessage.Call(uintptr(f.modeControl), cbSetCurSel, legacyModeIndex, 0)
	formProc(f.hwnd, wmCommand, idMode|cbnSelChange<<16, uintptr(f.modeControl))
	formProc(f.hwnd, wmCommand, idChange+1, 0)
	procSendMessage.Call(uintptr(f.ocr), bmSetCheck, bstChecked, 0)
	formProc(f.hwnd, wmCommand, idConvert, 0)
	got, ok := f.run()
	if !ok || got != want || calls != checks {
		t.Fatal("choix modifié après validation", got, calls)
	}
}

// Mesure les textes avec les polices réelles de Windows, sans ouvrir de fenêtre.
func TestNativeModeTextFitsDefaultFont(t *testing.T) {
	for _, dpi := range []density{96, 120, 144, 192} {
		font := loadFont(dpi)
		defer font.release()
		_, height := font.measure("Ag", 0)
		for _, mode := range nativeModes(conversion.Snapshot()) {
			if font.width(mode.label) > dpi.px(456) {
				t.Errorf("Le libellé est trop long à %d ppp. %q", dpi, mode.label)
			}
			_, h := font.measure(mode.note, dpi.px(604))
			if h == 0 || h > 3*height {
				t.Errorf("La note ne tient pas sur trois lignes à %d ppp. %q", dpi, mode.note)
			}
		}
	}
}
