package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"alchidocs/internal/linktest"
	"alchidocs/internal/tableau"
)

func simulateTables(t *testing.T) {
	t.Helper()
	extract, encode := extractTables, encodeTables
	t.Cleanup(func() { extractTables, encodeTables = extract, encode })
	extractTables = func(_ context.Context, b []byte, o tableau.Options) (tableau.Result, error) {
		return tableau.Result{Pages: 1, Tables: []tableau.Table{{Rows: [][]tableau.Cell{{{Text: string(b), Kind: tableau.Text}}}}}}, nil
	}
	encodeTables = func(tables []tableau.Table) ([]byte, error) {
		return []byte("classeur " + tables[0].Rows[0][0].Text), nil
	}
}

func TestTableauxLot(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	first := filepath.Join(in, "stock.PDF")
	second := filepath.Join(t.TempDir(), "stock.PDF")
	bad := filepath.Join(in, "températures.pdf")
	write(t, first, []byte("atelier"))
	write(t, bad, []byte("relevés"))
	write(t, second, []byte("réserve"))
	write(t, filepath.Join(in, "autre.jpg"), []byte("image"))
	write(t, filepath.Join(in, "archives", "entretien.pdf"), nil)
	occupied := filepath.Join(o.Out, "stock.xlsx")
	write(t, occupied, []byte("ancien"))
	var progress []int
	opts := PDFOptions{In: []string{in, second}, Out: o.Out, Progress: func(i, n int) {
		if n != 3 {
			t.Error(n)
		}
		progress = append(progress, i)
	}}
	n, refused, err := PreviewPDF(opts)
	if n != 3 || refused != 0 || err != nil {
		t.Fatal(n, refused, err)
	}
	extract := extractTables
	extractTables = func(ctx context.Context, b []byte, o tableau.Options) (tableau.Result, error) {
		if string(b) == "relevés" {
			return tableau.Result{}, fmt.Errorf("lecture : %w", tableau.ErrEncrypted)
		}
		return extract(ctx, b, o)
	}
	res, err := ExportPDF(t.Context(), opts)
	if err != nil || res.ExitCode() != 1 || len(res.Files) != 3 || !slices.Equal(progress, []int{0, 1, 2, 3}) {
		t.Fatal(res, progress, err)
	}
	if res.Files[1].PDF != bad || res.Files[1].Issues[0].Reason != "PDF chiffré" || res.Files[1].XLSX != "" {
		t.Fatal(res)
	}
	for path, want := range map[string]string{first: "atelier", second: "réserve", bad: "relevés", occupied: "ancien", filepath.Join(o.Out, "stock (2).xlsx"): "classeur atelier", filepath.Join(o.Out, "stock (3).xlsx"): "classeur réserve"} {
		if got := string(read(t, path)); got != want {
			t.Errorf("%s : %q", path, got)
		}
	}
	if files, err := os.ReadDir(o.Out); err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
}

func TestTableauxPartiels(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	pdf := filepath.Join(in, "entretien.pdf")
	write(t, pdf, []byte("planning"))
	opts := PDFOptions{In: []string{pdf}, Out: o.Out, Pages: []int{2, 3, 7}}
	res, err := ExportPDF(t.Context(), opts)
	if err != nil || res.ExitCode() != 0 || res.Files[0].Tables != 1 || res.Files[0].Rows != 1 {
		t.Fatal(res, err)
	}
	issues := []tableau.Issue{{Page: 3, Reason: "quadrillage incomplet"}, {Page: 7, Reason: "texte absent"}}
	extractTables = func(ctx context.Context, b []byte, o tableau.Options) (tableau.Result, error) {
		if !slices.Equal(o.Pages, opts.Pages) {
			t.Error(o.Pages)
		}
		row := []tableau.Cell{{Kind: tableau.Text, Text: "entretien"}}
		return tableau.Result{Pages: 3, Tables: []tableau.Table{{Rows: [][]tableau.Cell{row, row}}, {Rows: [][]tableau.Cell{row}}}, Issues: issues}, nil
	}
	res, err = ExportPDF(t.Context(), opts)
	if err != nil || res.ExitCode() != 1 || len(res.Files) != 1 {
		t.Fatal(res, err)
	}
	f := res.Files[0]
	if f.PDF != pdf || f.Pages != 3 || f.Tables != 2 || f.Rows != 3 || !slices.Equal(f.Issues, issues) || f.XLSX == "" {
		t.Fatal(f)
	}
}

func TestTableauxSansClasseur(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		reason string
	}{
		{"vide", nil, "aucun tableau"},
		{"chiffré", tableau.ErrEncrypted, "chiffré"},
		{"illisible", tableau.ErrUnreadable, "illisible"},
		{"lourd", tableau.ErrTooBig, "volumineux"},
		{"pages", tableau.ErrPages, "inexistante"},
		{"panique", nil, "inattendue"},
		{"encodage", nil, "création"},
		{"modifié", nil, "modification"},
		{"publication", nil, "non écrit"},
		{"scan", nil, "sans texte"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			simulateTables(t)
			in, o := dirs(t)
			pdf := filepath.Join(in, "bibliothèque.pdf")
			write(t, pdf, []byte("effectifs"))
			extract := extractTables
			extractTables = func(ctx context.Context, b []byte, o tableau.Options) (tableau.Result, error) {
				switch tc.name {
				case "panique":
					panic("lecture")
				case "modifié":
					write(t, pdf, []byte("effectifs modifiés"))
				case "encodage", "publication":
				case "scan":
					return tableau.Result{Issues: []tableau.Issue{{Page: 1, Reason: "sans texte"}}}, nil
				default:
					return tableau.Result{}, tc.err
				}
				return extract(ctx, b, o)
			}
			if tc.name == "encodage" {
				encodeTables = func([]tableau.Table) ([]byte, error) { return nil, errors.New("échec") }
			}
			if tc.name == "publication" {
				old := rename
				t.Cleanup(func() { rename = old })
				rename = func(src, dst string) error {
					if filepath.Dir(src) != o.Out || filepath.Ext(src) != ".tmp" || string(read(t, src)) != "classeur effectifs" {
						t.Error(src)
					}
					return os.ErrPermission
				}
			}
			res, err := ExportPDF(t.Context(), PDFOptions{In: o.In, Out: o.Out})
			if err != nil || res.ExitCode() != 1 || len(res.Files) != 1 {
				t.Fatal(res, err)
			}
			f := res.Files[0]
			if f.XLSX != "" || f.Tables != 0 || f.Rows != 0 || len(f.Issues) != 1 || !strings.Contains(f.Issues[0].Reason, tc.reason) {
				t.Fatal(f)
			}
			if files, err := os.ReadDir(o.Out); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		})
	}
}

func TestTableauxRefusAvantEcriture(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	pdf := filepath.Join(in, "stock.pdf")
	write(t, pdf, []byte("stock"))
	for _, opts := range []PDFOptions{
		{Out: o.Out}, {In: o.In}, {In: o.In, Out: in}, {In: []string{pdf}, Out: in},
		{In: o.In, Out: o.Out, Pages: []int{1}}, {In: []string{pdf, pdf}, Out: o.Out, Pages: []int{1}},
		{In: []string{pdf}, Out: o.Out, Pages: []int{2, 1}}, {In: []string{pdf}, Out: o.Out, Pages: []int{0}},
		{In: make([]string, maxInputEntries+1), Out: o.Out},
	} {
		if _, err := ExportPDF(t.Context(), opts); err == nil {
			t.Error("commande acceptée", len(opts.In), opts.Pages)
		}
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestTableauxLien(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	pdf := filepath.Join(t.TempDir(), "original.pdf")
	write(t, pdf, []byte("stock"))
	linktest.Symlink(t, pdf, filepath.Join(in, "stock.pdf"))
	res, err := ExportPDF(t.Context(), PDFOptions{In: o.In, Out: o.Out})
	if err != nil || res.ExitCode() != 1 || res.Files[0].Issues[0].Reason != special {
		t.Fatal(err, res)
	}
}

func TestTableauxLimiteDossier(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	pdf := filepath.Join(in, "stock.pdf")
	write(t, pdf, []byte("atelier"))
	for i := 1; i < maxInputEntries; i++ {
		write(t, filepath.Join(in, fmt.Sprintf("relevé-%d.txt", i)), nil)
	}
	if n, _, err := PreviewPDF(PDFOptions{In: o.In, Out: o.Out}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := ExportPDF(t.Context(), PDFOptions{In: []string{in, pdf}, Out: o.Out}); err == nil || !strings.Contains(err.Error(), "1000") {
		t.Fatal(err)
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestTableauxNomReserve(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	path := filepath.Join(in, "~$stock.pdf")
	write(t, path, []byte("stock"))
	res, err := ExportPDF(t.Context(), PDFOptions{In: []string{path}, Out: o.Out})
	if err != nil || res.ExitCode() != 1 || res.Files[0].Issues[0].Reason != reserved {
		t.Fatal(err, res)
	}
}

func TestTableauxNomPrisPendantEcriture(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	write(t, filepath.Join(in, "stock.pdf"), []byte("atelier"))
	other := filepath.Join(o.Out, "stock.xlsx")
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(src, dst string) error {
		if dst == other {
			write(t, other, []byte("autre"))
		}
		return old(src, dst)
	}
	res, err := ExportPDF(t.Context(), PDFOptions{In: o.In, Out: o.Out})
	if err != nil || res.ExitCode() != 0 || res.Files[0].XLSX != filepath.Join(o.Out, "stock (2).xlsx") || string(read(t, other)) != "autre" {
		t.Fatal(err, res)
	}
}

func TestTableauxInterruption(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	write(t, filepath.Join(in, "stock.pdf"), []byte("atelier"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	encodeTables = func([]tableau.Table) ([]byte, error) { cancel(); return []byte("classeur"), nil }
	_, err := ExportPDF(ctx, PDFOptions{In: o.In, Out: o.Out})
	if !errors.Is(err, ErrInterrupted) {
		t.Fatal(err)
	}
	wantNames(t, o.Out)
}

func TestTableauxAvantRenommage(t *testing.T) {
	for _, action := range []string{"pendant lecture", "collision puis modification", "collision puis arrêt"} {
		t.Run(action, func(t *testing.T) {
			simulateTables(t)
			in, o := dirs(t)
			pdf := filepath.Join(in, "stock.pdf")
			write(t, pdf, []byte("16"))
			info, err := os.Stat(pdf)
			if err != nil {
				t.Fatal(err)
			}
			change := func() {
				write(t, pdf, []byte("18"))
				if err := os.Chtimes(pdf, info.ModTime(), info.ModTime()); err != nil || changed(pdf, info) {
					t.Fatal("taille, date ou identité différente", err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			extract := extractTables
			extractTables = func(ctx context.Context, b []byte, opts tableau.Options) (tableau.Result, error) {
				if action == "pendant lecture" {
					change()
				}
				return extract(ctx, b, opts)
			}
			old := rename
			t.Cleanup(func() { rename = old })
			attempts := 0
			rename = func(src, dst string) error {
				attempts++
				if attempts == 1 && action != "pendant lecture" {
					if action == "collision puis arrêt" {
						cancel()
					} else {
						change()
					}
					return os.ErrExist
				}
				return old(src, dst)
			}
			res, err := ExportPDF(ctx, PDFOptions{In: o.In, Out: o.Out})
			if action == "collision puis arrêt" {
				if !errors.Is(err, ErrInterrupted) || attempts != 1 {
					t.Error(err, attempts)
				}
			} else if err != nil || len(res.Files) != 1 || res.Files[0].XLSX != "" || len(res.Files[0].Issues) != 1 || res.Files[0].Issues[0].Reason != changing {
				t.Error(err, res)
			}
			wantNames(t, o.Out)
		})
	}
}

func TestTableauxNomUTF8(t *testing.T) {
	in, o := dirs(t)
	bad := filepath.Join(in, "relev\xe9.pdf")
	for _, opts := range []PDFOptions{{In: []string{bad}, Out: o.Out}, {In: o.In, Out: o.Out + "\xff"}} {
		if _, _, err := PreviewPDF(opts); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Error("nom non représentable", err)
		}
	}
}

func TestTableauxSortieIncertaine(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	write(t, filepath.Join(in, "stock.pdf"), []byte("16"))
	old := rename
	t.Cleanup(func() { rename = old })
	var temp, workbook string
	rename = func(src, dst string) error {
		temp, workbook = src, dst
		return &moveResidual{src: src, dst: dst}
	}
	res, err := ExportPDF(t.Context(), PDFOptions{In: o.In, Out: o.Out})
	if err != nil || res.ExitCode() != 1 || len(res.Files) != 1 || len(res.Files[0].Issues) != 1 || res.Files[0].XLSX != "" {
		t.Fatal(res, err)
	}
	reason := res.Files[0].Issues[0].Reason
	if temp == "" || !strings.Contains(reason, temp) || !strings.Contains(reason, workbook) {
		t.Fatal(reason)
	}
	wantNames(t, o.Out, filepath.Base(temp))
}

func TestTableauxIdentiteChemin(t *testing.T) {
	in, o := dirs(t)
	pdf := filepath.Join(in, "stock.pdf")
	write(t, pdf, []byte("16"))
	other := t.TempDir()
	write(t, filepath.Join(other, "stock.pdf"), []byte("18"))
	// Reproduire sur Windows la résolution de lien/.. par Linux.
	raw := filepath.Join(in, "lien") + string(filepath.Separator) + ".."
	old := stat
	t.Cleanup(func() { stat = old })
	stat = func(path string) (os.FileInfo, error) {
		return os.Stat(strings.Replace(path, raw, other, 1))
	}
	for _, opts := range []PDFOptions{
		{In: []string{raw}, Out: o.Out},
		{In: []string{raw + string(filepath.Separator) + "stock.pdf"}, Out: o.Out},
		{In: o.In, Out: raw + string(filepath.Separator) + "classeurs"},
	} {
		if _, _, err := PreviewPDF(opts); err == nil {
			t.Error("autre chemin accepté", opts)
		}
	}
}

func TestPDFRenommageIncertain(t *testing.T) {
	for _, ext := range []string{".docx", ".xlsx", ".pptx", "-page-001.png", "-page-002.jpeg"} {
		t.Run(ext, func(t *testing.T) {
			in, o := dirs(t)
			mkdir(t, o.Out)
			pdf := filepath.Join(in, "stock.pdf")
			write(t, pdf, []byte("16"))
			info, err := os.Stat(pdf)
			if err != nil {
				t.Fatal(err)
			}
			old := rename
			t.Cleanup(func() { rename = old })
			var temp, dest string
			rename = func(src, dst string) error {
				if temp != "" {
					t.Fatal("nouvelle tentative après une publication incertaine")
				}
				temp, dest = src, dst
				if err := old(src, dst); err != nil {
					t.Fatal(err)
				}
				if ext == ".xlsx" {
					// Même taille et même date, mais un autre fichier.
					published, err := os.Stat(dst)
					if err != nil {
						t.Fatal(err)
					}
					write(t, src, []byte("autres"))
					if err := os.Chtimes(src, published.ModTime(), published.ModTime()); err != nil {
						t.Fatal(err)
					}
					return os.ErrExist
				}
				return errors.New("réponse perdue")
			}
			var f PDFFile
			path := f.publish(t.Context(), Entry{Path: pdf, Info: info}, o.Out, []byte("16"), []byte("sortie"), ext, "échec")
			if path != "" || temp == "" || len(f.Issues) != 1 || !PDFReview(f.Issues[0]) ||
				!strings.Contains(f.Issues[0].Reason, temp) || !strings.Contains(f.Issues[0].Reason, dest) {
				t.Fatal(path, f.Issues)
			}
			if string(read(t, dest)) != "sortie" || ext == ".xlsx" && string(read(t, temp)) != "autres" {
				t.Fatal("sortie ou remplaçant modifié")
			}
		})
	}
}
