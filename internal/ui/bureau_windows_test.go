package ui

import (
	"alchidocs/internal/cli"
	"alchidocs/internal/conversion"
	"alchidocs/internal/run"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFormulaireBureau(t *testing.T) {
	run.AdditionalFormat = func(n string) bool { return filepath.Ext(n) == ".docx" }
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) { return nil, "", "", nil }
	t.Cleanup(func() { run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	modes := nativeModes(conversion.Snapshot())
	if !nativeLegacyAllowed(modes, 1) || modes[1].label != run.BureauLabel {
		t.Fatal(modes[1])
	}
	check := func(f cli.Form) (string, bool) { return "Essai", f.Bureau }
	f := &formWindow{modes: modes, check: check}
	for _, k := range []int{0, 1, 2, 0} {
		f.modeIndex = k
		if _, ok := f.evaluateForm(); ok != (k == 1) {
			t.Fatal(k)
		}
	}
	t.Run("sélecteur natif", func(t *testing.T) {
		if os.Getenv("ALCHIDOCS_ESSAI_FENETRES") != "1" {
			t.Skip("fenêtre réelle sur poste de recette")
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		w, e := openForm(cli.Form{}, check)
		if e != nil {
			t.Fatal(e)
		}
		procSendMessage.Call(uintptr(w.modeControl), cbSetCurSel, 1, 0)
		formProc(w.hwnd, wmCommand, uintptr(idMode|cbnSelChange<<16), uintptr(w.modeControl))
		if !strings.Contains(windowText(w.group), "uniquement les images") {
			t.Error("libellé du regroupement", windowText(w.group))
		}
		if !enabled(w.convert) || !w.form.Bureau {
			w.destroy()
			t.Fatal("mode mixte indisponible")
		}
		post(w.hwnd, wmCommand, idConvert)
		if form, ok := w.run(); !ok || !form.Bureau {
			t.Fatal(form, ok)
		}
	})
}
