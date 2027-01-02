package ui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"alchidocs/internal/cli"
	"alchidocs/internal/conversion"
	"alchidocs/internal/run"
)

var (
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procSelectObject        = gdi32.NewProc("SelectObject")
	procGetTextExtent       = gdi32.NewProc("GetTextExtentPoint32W")
	procEnableWindow        = user32.NewProc("EnableWindow")
	procGetFocus            = user32.NewProc("GetFocus")
	procIsDialogMessage     = user32.NewProc("IsDialogMessageW")
	procSetFocus            = user32.NewProc("SetFocus")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procBrowseForFolder     = shell32.NewProc("SHBrowseForFolderW")
	procGetPathFromIDList   = shell32.NewProc("SHGetPathFromIDListW")
)

const (
	wsSysMenu = 0x00080000 // la croix
	wsBorder  = 0x00800000
	wsTabStop = 0x00010000

	esAutoHScroll   = 0x0080
	esReadOnly      = 0x0800
	bsDefPushButton = 0x0001
	bsAutoCheckBox  = 0x0003
	cbsDropDownList = 0x0003
	wsVScroll       = 0x00200000
	ssNoPrefix      = 0x0080 // « & » est un caractère comme un autre
	ssEditControl   = 0x2000 // coupe aussi un chemin trop long pour la ligne

	wmActivate   = 0x0006
	wmSetFocus   = 0x0007
	wmCommand    = 0x0111
	dmGetDefID   = 0x0400
	dcHasDefID   = 0x534B
	bmGetCheck   = 0x00F0
	bmSetCheck   = 0x00F1
	bstChecked   = 1
	cbAddString  = 0x0143
	cbGetCurSel  = 0x0147
	cbSetCurSel  = 0x014E
	cbnSelChange = 1
	waInactive   = 0
	idConvert    = 1  // IDOK : IsDialogMessage l'envoie pour Entrée
	idClose      = 2  // IDCANCEL : et celui-ci pour Échap
	idMode       = 11 // sélecteur natif de conversion
	idOCR        = 12
	idGroup      = 10  // la case à cocher
	idChange     = 100 // « Changer… » de la première ligne, puis 101, 102, 103
	lowWordMask  = 0xFFFF

	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	bifReturnOnlyFSDirs = 0x0001
	bifNewDialogStyle   = 0x0040
	bffmInitialized     = 1
	bffmSetSelection    = 0x0400 + 103 // BFFM_SETSELECTIONW
)

type browseInfo struct {
	owner       windows.HWND
	root        uintptr
	displayName *uint16
	title       *uint16
	flags       uint32
	callback    uintptr
	param       *uint16 // le dossier de départ
	image       int32
}

// formWindow est la fenêtre de lancement. Elle vit sur le thread de ShowForm.
type formWindow struct {
	hwnd                             windows.HWND
	rows                             [4]formRow
	line, group, ocr, convert, close windows.HWND
	modeName, modeControl, modeNote  windows.HWND
	modes                            []nativeMode
	modeIndex                        int
	warnings                         windows.HWND // dossiers placés sur un autre ordinateur
	focus                            windows.HWND // contrôle à retrouver quand la fenêtre redevient active
	report                           windows.HWND
	font                             messageFont
	dpi                              density
	lineText, warningText            string

	form    cli.Form
	check   func(cli.Form) (string, bool)
	allowed bool // « Convertir » est permis
	ended   bool
	proceed bool
}

type formRow struct {
	label, button, prompt string
	dir                   *string // dans form
	name, field, change   windows.HWND
}

// form est la fenêtre ouverte, pour formProc ; il n'y en a jamais deux.
var form *formWindow

var errNoForm = errors.New("fenêtre refusée par Windows")

// ShowForm montre la fenêtre de lancement jusqu'à « Convertir » ou « Fermer ».
// Lancée sans bureau visible (tâche planifiée), elle n'échoue pas : elle attend.
func (w *Windows) ShowForm(initial cli.Form, check func(cli.Form) (line string, ok bool)) (chosen cli.Form, proceed bool, err error) {
	// La fenêtre et le choix d'un dossier restent sur un seul thread.
	prepareDisplay()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Le choix d'un dossier l'exige. S_FALSE : déjà fait, à équilibrer aussi.
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != windows.Errno(windows.S_FALSE) {
		return initial, false, err
	}
	defer windows.CoUninitialize()

	f, err := openForm(initial, check)
	if err != nil {
		return initial, false, err
	}
	chosen, proceed = f.run()
	w.pdfExport = chosen.PDFExport() && proceed
	return chosen, proceed, nil
}

// openForm crée et montre la fenêtre.
func openForm(initial cli.Form, check func(cli.Form) (string, bool)) (*formWindow, error) {
	f, err := createForm(initial, check)
	if err != nil {
		return nil, err
	}
	procShowWindow.Call(uintptr(f.hwnd), swShow)
	procSetForegroundWindow.Call(uintptr(f.hwnd))
	procSetFocus.Call(uintptr(f.focus))
	return f, nil
}

func createForm(initial cli.Form, check func(cli.Form) (string, bool)) (*formWindow, error) {
	prepareDisplay()
	f := &formWindow{form: initial, check: check, modes: nativeModes(conversion.Snapshot()), modeIndex: legacyModeIndex}
	f.rows = [4]formRow{
		{label: "Fichiers à convertir :", button: "Changer le dossier à convertir…",
			prompt: "Dossier des fichiers à convertir :", dir: &f.form.In},
		{label: "PDF créés :", button: "Changer le dossier des PDF…",
			prompt: "Dossier où créer les PDF :", dir: &f.form.Out},
		{label: "Originaux convertis :", button: "Changer le dossier des originaux…",
			prompt: "Dossier où ranger les originaux convertis :", dir: &f.form.Done},
		{label: "Fichiers en erreur :", button: "Changer le dossier des erreurs…",
			prompt: "Dossier où ranger les fichiers en erreur :", dir: &f.form.Errors},
	}
	form = f
	if !f.create() {
		f.destroy()
		return nil, errNoForm
	}
	return f, nil
}

// create place les contrôles dans l'ordre de lecture : c'est aussi celui de la
// touche Tab, et chaque champ prend pour nom, dans l'arbre d'accessibilité, le
// libellé créé juste avant lui.
func (f *formWindow) create() bool {
	f.hwnd = createTopWindow(formClass(), wsCaption|wsSysMenu)
	if f.hwnd == 0 {
		return false
	}
	f.dpi = windowDPI(f.hwnd)
	f.font = loadFont(f.dpi)
	f.modeName = createControl("STATIC", "Conversion :", 0, f.hwnd, 0)
	f.modeControl = createControl("COMBOBOX", "", wsTabStop|wsVScroll|cbsDropDownList, f.hwnd, idMode)
	f.modeNote = createControl("STATIC", "", ssNoPrefix|ssEditControl, f.hwnd, 0)
	if f.modeName == 0 || f.modeControl == 0 || f.modeNote == 0 {
		return false
	}
	for _, mode := range f.modes {
		text, err := boxText(mode.label)
		if err != nil {
			return false
		}
		result, _, _ := procSendMessage.Call(uintptr(f.modeControl), cbAddString, 0, uintptr(unsafe.Pointer(text)))
		if int32(result) < 0 {
			return false
		}
	}
	if f.form.Excel {
		f.modeIndex = excelModeIndex
	} else if f.form.Word {
		f.modeIndex = wordModeIndex
	}
	result, _, _ := procSendMessage.Call(uintptr(f.modeControl), cbSetCurSel, uintptr(f.modeIndex), 0)
	if int(int32(result)) != f.modeIndex {
		return false
	}
	for i := range f.rows {
		r := &f.rows[i]
		r.name = createControl("STATIC", r.label, 0, f.hwnd, 0)
		r.field = createControl("EDIT", "", wsTabStop|wsBorder|esReadOnly|esAutoHScroll, f.hwnd, 0)
		r.change = createControl("BUTTON", r.button, wsTabStop, f.hwnd, idChange+uint16(i))
		if r.name == 0 || r.field == 0 || r.change == 0 {
			return false
		}
	}
	if f.form.Report != "" {
		f.report = createControl("STATIC", "", ssNoPrefix, f.hwnd, 0)
		if f.report == 0 {
			return false
		}
	}
	f.line = createControl("STATIC", "", ssNoPrefix|ssEditControl, f.hwnd, 0)
	f.warnings = createControl("STATIC", "", ssNoPrefix|ssEditControl, f.hwnd, 0)
	groupLabel := "Regrouper les fichiers du même nom en un seul PDF"
	if run.BureauInstalled() {
		groupLabel = "Regrouper uniquement les images du même nom"
	}
	f.group = createControl("BUTTON", groupLabel, wsTabStop|bsAutoCheckBox, f.hwnd, idGroup)
	f.ocr = createControl("BUTTON", "Rendre le texte cherchable (OCR) — à vérifier sur l’image", wsTabStop|bsAutoCheckBox, f.hwnd, idOCR)
	f.convert = createControl("BUTTON", "Convertir", wsTabStop|bsDefPushButton, f.hwnd, idConvert)
	f.close = createControl("BUTTON", "Fermer", wsTabStop, f.hwnd, idClose)
	if f.line == 0 || f.warnings == 0 || f.ocr == 0 || f.group == 0 || f.convert == 0 || f.close == 0 {
		return false
	}

	if f.form.Dropped {
		enable(f.rows[0].change, false)
	}
	if f.form.OCR {
		procSendMessage.Call(uintptr(f.ocr), bmSetCheck, bstChecked, 0)
	}
	if f.form.Group {
		procSendMessage.Call(uintptr(f.group), bmSetCheck, bstChecked, 0)
	}
	f.update(true)
	switch {
	case !f.activeMode():
		f.focus = f.modeControl
	case f.allowed:
		f.focus = f.convert
	case f.form.Dropped:
		f.focus = f.rows[1].change
	default:
		f.focus = f.rows[0].change
	}
	return true
}

// run traite les messages jusqu'à la fin, puis détruit la fenêtre.
func (f *formWindow) run() (chosen cli.Form, proceed bool) {
	defer f.destroy() // même si check panique
	var m message
	for {
		// 0 : WM_QUIT ; -1 : erreur.
		if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return f.form, f.proceed
		}
		// Tab, Entrée et Échap, comme dans une boîte de dialogue.
		if r, _, _ := procIsDialogMessage.Call(uintptr(f.hwnd), uintptr(unsafe.Pointer(&m))); r == 0 {
			procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}

func (f *formWindow) destroy() {
	if f.hwnd != 0 {
		procDestroyWindow.Call(uintptr(f.hwnd))
		f.hwnd = 0
		f.font.release()
	}
}

// end arrête run. Une seule fois : un second WM_QUIT fermerait aussitôt la
// fenêtre suivante de ce thread.
func (f *formWindow) end(proceed bool) {
	if f.ended {
		return
	}
	f.ended, f.proceed = true, proceed && f.allowed && f.activeMode()
	if !f.form.PDFExport() {
		checked, _, _ := procSendMessage.Call(uintptr(f.group), bmGetCheck, 0, 0)
		f.form.Group = checked == bstChecked
		checked, _, _ = procSendMessage.Call(uintptr(f.ocr), bmGetCheck, 0, 0)
		f.form.OCR = checked == bstChecked
	}
	procPostQuitMessage.Call(0)
}

// command répond à un bouton, à Entrée ou à Échap.
func (f *formWindow) command(id uintptr) {
	switch {
	case id == idConvert && f.allowed && f.activeMode(): // Entrée arrive ici même si le bouton est grisé
		f.end(true)
	case id == idClose:
		f.end(false)
	case id >= idChange && id < idChange+uintptr(len(f.rows)):
		r := &f.rows[id-idChange]
		if !f.canChange(r) {
			return
		}
		switch dir, err := choose(f.hwnd, r.prompt, *r.dir); {
		case err != nil:
			refuse(f.hwnd)
		case dir != "":
			f.setDir(r, dir)
		}
	}
}

func (f *formWindow) setDir(r *formRow, dir string) {
	if !f.canChange(r) {
		return
	}
	*r.dir = dir
	if f.hwnd != 0 {
		setWindowText(r.field, f.font.shown(dir, f.dpi.px(fieldWidth)-f.dpi.px(fieldBorder)))
	}
	f.update(false)
}

// readMode reads the current native selection, not the last notification. A
// dropped / synthetic WM_COMMAND must never bypass the execution guard.
func (f *formWindow) readMode() int {
	if f.modeControl == 0 {
		return f.modeIndex
	} // pure tests have no native handle
	v, _, _ := procSendMessage.Call(uintptr(f.modeControl), cbGetCurSel, 0, 0)
	return int(int32(v))
}
func (f *formWindow) legacySelected() bool { return nativeLegacyAllowed(f.modes, f.readMode()) }

// Un clic peut précéder la notification du changement de conversion.
func (f *formWindow) activeMode() bool {
	i := f.readMode()
	m := nativeModeAt(f.modes, i)
	if i != f.modeIndex {
		return false
	}
	switch i {
	case pptxModeIndex:
		return m.pptx
	case pngModeIndex:
		return m.image == "png"
	case jpegModeIndex:
		return m.image == "jpeg"
	case excelModeIndex:
		return m.excel && !m.odf
	case wordModeIndex:
		return m.word && !m.odf
	case odtModeIndex:
		return m.word && m.odf
	case odsModeIndex:
		return m.excel && m.odf
	default:
		return nativeLegacyAllowed(f.modes, i)
	}
}

func (f *formWindow) canChange(r *formRow) bool {
	if f.ended || !f.activeMode() || r == &f.rows[0] && f.form.Dropped {
		return false
	}
	return f.legacySelected() || r == &f.rows[0] || r == &f.rows[1]
}

// evaluateForm never scans the historical folder in a new direction.
func (f *formWindow) evaluateForm() (line string, ok bool) {
	f.form.Excel, f.form.Word, f.form.ODF = false, false, false
	f.form.PPTX, f.form.Image = false, ""
	f.form.Bureau = false
	if !f.activeMode() {
		return "Conversion indisponible pour ce choix. Rien ne sera lu, converti ou déplacé.", false
	}
	mode := nativeModeAt(f.modes, f.modeIndex)
	f.form.Excel, f.form.Word, f.form.ODF = mode.excel, mode.word, mode.odf
	f.form.PPTX, f.form.Image = mode.pptx, mode.image
	f.form.Bureau = f.modeIndex == 1 && run.BureauReady()
	return f.check(f.form)
}

// update recalcule la ligne, le droit de convertir et les avertissements.
func (f *formWindow) update(initial bool) {
	if f.ended {
		return
	}
	f.modeIndex = f.readMode()
	legacy := f.legacySelected()
	mode := nativeModeAt(f.modes, f.modeIndex)
	setWindowText(f.modeNote, mode.note)
	out := &f.rows[1]
	if mode.pptx {
		out.label, out.button, out.prompt = "Présentations créées :", "Changer le dossier des présentations…", "Dossier où créer les présentations :"
	} else if mode.image != "" {
		out.label, out.button, out.prompt = "Images créées :", "Changer le dossier des images…", "Dossier où créer les images :"
	} else if mode.word && mode.odf {
		out.label, out.button, out.prompt = "Documents ODT créés :", "Changer le dossier des documents…", "Dossier où créer les documents ODT :"
	} else if mode.word {
		out.label, out.button, out.prompt = "Documents Word créés :", "Changer le dossier des documents…", "Dossier où créer les documents Word :"
	} else if mode.excel {
		out.label, out.button, out.prompt = "Classeurs créés :", "Changer le dossier des classeurs…", "Dossier où créer les classeurs :"
	} else {
		out.label, out.button, out.prompt = "PDF créés :", "Changer le dossier des PDF…", "Dossier où créer les PDF :"
	}
	if f.hwnd != 0 {
		setWindowText(out.name, out.label)
		setWindowText(out.change, out.button)
	}
	for i, r := range f.rows {
		on := legacy || mode.exportPDF() && i < 2
		enable(r.name, on)
		enable(r.field, on)
		enable(r.change, on && !(i == 0 && f.form.Dropped))
	}
	if f.report != 0 {
		enable(f.report, legacy)
	}
	enable(f.group, legacy)
	enable(f.ocr, legacy)
	line, ok := f.evaluateForm()
	f.allowed = ok
	f.lineText = line
	setWindowText(f.line, line)
	enable(f.convert, ok)
	var list []string
	if legacy || mode.exportPDF() {
		list = cli.RemoteWarnings(f.form)
	}
	f.warningText = strings.Join(list, "\n")
	setWindowText(f.warnings, f.warningText)
	if f.hwnd != 0 {
		f.arrange(initial, 0)
	}
}

// Un déplacement entre écrans ne doit ni relire les dossiers ni modifier
// la sélection. Seuls les textes déjà calculés sont mesurés à nouveau.
func (f *formWindow) arrange(initial bool, suggested uintptr) {
	font, dpi := f.font, f.dpi
	m := formMetrics{dpi: dpi, report: f.report != 0}
	_, height := font.measure("Ag", 0)
	m.text = max(dpi.px(17), height)
	for _, r := range f.rows {
		m.label = max(m.label, font.width(r.label))
		m.button = max(m.button, font.width(r.button))
	}
	m.label += dpi.px(2)
	width := m.contentWidth() - dpi.px(4)
	_, note := font.measure(nativeModeAt(f.modes, f.modeIndex).note, width)
	_, line := font.measure(f.lineText, width)
	m.note = max(2*m.text, note)
	m.line = max(m.text, line)
	if f.warningText != "" {
		_, warnings := font.measure(f.warningText, width)
		m.warnings = max(m.text, warnings)
	}
	frame := frameFor(f.hwnd, wsCaption|wsSysMenu, dpi, suggested)
	l := layoutForm(m, frame.work.bottom-frame.work.top-frame.borderHeight)
	font.place(f.modeName, l.modeName)
	// La hauteur fournie à Windows comprend la liste dépliée.
	combo := l.mode
	combo.h = dpi.px(240)
	font.place(f.modeControl, combo)
	font.place(f.modeNote, l.note)
	for i, r := range f.rows {
		row := l.rows[i]
		font.place(r.name, row.name)
		font.place(r.field, row.field)
		font.place(r.change, row.change)
		if initial || suggested != 0 {
			setWindowText(r.field, font.shown(*r.dir, row.field.w-dpi.px(fieldBorder)))
		}
	}
	if f.report != 0 {
		const label = "Suivi : "
		font.place(f.report, l.report)
		setWindowText(f.report, label+font.shown(f.form.Report, width-font.width(label)))
	}
	font.place(f.line, l.line)
	font.place(f.warnings, l.warnings)
	font.place(f.group, l.group)
	font.place(f.ocr, l.ocr)
	font.place(f.convert, l.convert)
	font.place(f.close, l.close)
	frame.place(f.hwnd, l.width, l.height, initial)
}

func enable(hwnd windows.HWND, on bool) {
	var v uintptr
	if on {
		v = 1
	}
	procEnableWindow.Call(uintptr(hwnd), v)
}

func formProc(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmDPIChanged:
		if form.hwnd == hwnd && form.close != 0 {
			old := form.font
			form.dpi = density(wParam & lowWordMask)
			form.font = loadFont(form.dpi)
			form.arrange(false, lParam)
			old.release()
			return 0
		}
	case wmClose:
		form.end(false)
		return 0
	case wmCommand:
		if wParam&lowWordMask == idMode && wParam>>16&lowWordMask == cbnSelChange && lParam == uintptr(form.modeControl) {
			form.update(false)
			return 0
		}
		if wParam>>16&lowWordMask == 0 { // un clic, pas une autre notification
			form.command(wParam & lowWordMask)
		}
		return 0
	case dmGetDefID:
		return dcHasDefID<<16 | idConvert
	case wmActivate: // sans cela, revenir à la fenêtre perdrait le contrôle actif
		if wParam&lowWordMask == waInactive {
			if focus, _, _ := procGetFocus.Call(); focus != 0 && focus != uintptr(hwnd) {
				form.focus = windows.HWND(focus)
			}
		}
	case wmSetFocus:
		procSetFocus.Call(uintptr(form.focus))
		return 0
	}
	r, _, _ := procDefWindowProc.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

// formClass enregistre une seule fois la classe de la fenêtre.
var formClass = sync.OnceValue(func() *uint16 {
	return registerClass("AlchidocsLancement", windows.NewCallback(formProc))
})

var errBadFolder = errors.New("dossier inutilisable")

// choose et refuse ouvrent des fenêtres ; les tests les remplacent.
var (
	choose = chooseFolder
	refuse = refuseFolder
)

// refuseFolder dit que l'élément choisi ne convient pas.
func refuseFolder(owner windows.HWND) {
	text, err := boxText("Ce dossier ne peut pas être utilisé : choisissez-en un autre.")
	if err != nil {
		return
	}
	caption, err := boxText(title)
	if err != nil {
		return
	}
	_, _ = windows.MessageBox(owner, text, caption, windows.MB_OK|windows.MB_ICONERROR)
}

// chooseFolder ouvre le choix de dossier de Windows, placé sur start. Vide sans
// erreur : la personne renonce. errBadFolder : ce qu'elle a choisi n'a pas de
// chemin utilisable (plus de 260 caractères, élément qui n'est pas un dossier).
func chooseFolder(owner windows.HWND, prompt, start string) (string, error) {
	text, err := boxText(prompt)
	if err != nil {
		return "", nil
	}
	from, err := boxText(existing(start))
	if err != nil {
		return "", nil
	}
	var path [windows.MAX_PATH]uint16
	info := browseInfo{
		owner:       owner,
		displayName: &path[0],
		title:       text,
		flags:       bifReturnOnlyFSDirs | bifNewDialogStyle,
		callback:    browseCallback(),
		param:       from,
	}
	list, _, _ := procBrowseForFolder.Call(uintptr(unsafe.Pointer(&info)))
	if list == 0 {
		return "", nil
	}
	ok, _, _ := procGetPathFromIDList.Call(list, uintptr(unsafe.Pointer(&path[0])))
	procCoTaskMemFree.Call(list)
	if ok == 0 {
		return "", errBadFolder
	}
	return usableFolder(windows.UTF16ToString(path[:]))
}

// usableFolder rend path si c'est bien un dossier.
func usableFolder(path string) (string, error) {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", errBadFolder
	}
	return path, nil
}

// procCoTaskMemFree : windows.CoTaskMemFree demande un unsafe.Pointer, que
// go vet refuse de tirer d'un nombre.
var procCoTaskMemFree = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")

// browseCallback place le choix de dossier sur le dossier de départ.
var browseCallback = sync.OnceValue(func() uintptr {
	return windows.NewCallback(func(hwnd windows.HWND, msg uint32, _, param uintptr) uintptr {
		if msg == bffmInitialized {
			procSendMessage.Call(uintptr(hwnd), bffmSetSelection, 1, param)
		}
		return 0
	})
})

// existing rend dir, ou le plus proche dossier parent s'il n'existe pas encore.
func existing(dir string) string {
	for {
		parent := filepath.Dir(dir)
		if info, err := os.Stat(dir); err == nil && info.IsDir() || parent == dir {
			return dir
		}
		dir = parent
	}
}
