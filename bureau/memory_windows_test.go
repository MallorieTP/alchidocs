package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Le générateur reste hors des deux processus mesurés. Des parties annexes
// inertes complètent les 100 Mio, sans dépasser le rapport de compression.
func fullArchive(t *testing.T) []byte {
	parts := officeFixture()
	remaining := MaxExpanded
	var text strings.Builder
	for range 16 {
		text.WriteString("<p><r><t>" + strings.Repeat("a ", (1<<19)-64) + "</t></r></p>")
	}
	parts[2][1] = strings.Replace(parts[2][1], "<p><r><t>FICTIF</t></r></p>", text.String(), 1)
	for _, p := range parts {
		remaining -= len(p[1])
	}
	for remaining > MaxEntry {
		size := min(MaxEntry, remaining-MaxEntry)
		parts = append(parts, [2]string{fmt.Sprintf("customXml/bloc%d.bin", len(parts)), strings.Repeat(" ", size)})
		remaining -= size
	}
	// Les derniers 16 Mio se répartissent entre deux entrées. Le stockage
	// direct remplace la compression à environ 1/8 pour ajuster la taille.
	build := func(stored, pad int) []byte {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		w.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) { return flate.NewWriter(out, flate.HuffmanOnly) })
		add := func(name, content string, method uint16, comment int) {
			f, e := w.CreateHeader(&zip.FileHeader{Name: name, Method: method, Comment: strings.Repeat(" ", comment)})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = io.WriteString(f, content); e != nil {
				t.Fatal(e)
			}
		}
		for _, p := range parts {
			add(p[0], p[1], zip.Deflate, 0)
		}
		for j := len(parts); j < MaxEntries-2; j++ {
			add(fmt.Sprintf("customXml/vide%d.bin", j), "", zip.Store, 0)
		}
		add("customXml/a.bin", strings.Repeat(" ", remaining-stored), zip.Deflate, pad)
		add("customXml/b.bin", strings.Repeat(" ", stored), zip.Store, 0)
		if e := w.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	stored := (MaxInput-len(build(0, 0)))*8/7 - 16384
	pad := MaxInput - len(build(stored, 0))
	if pad < 0 || pad > 65535 {
		t.Fatal(stored, pad)
	}
	return build(stored, pad)
}

// PDF de 50 Mio. Huit flux de page, codes sur deux octets, huit millions
// de termes et presque 32 Mio extraits, y compris les espaces de séparation.
func fullPDF(t *testing.T) []byte {
	var b bytes.Buffer
	b.Grow(MaxOutput)
	b.WriteString("%PDF-1.7\n")
	offsets := []int{0}
	obj := func(content string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets)-1, content)
	}
	stream := func(s string) { obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s), s)) }
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Count 8 /Kids [7 0 R 9 0 R 11 0 R 13 0 R 15 0 R 17 0 R 19 0 R 21 0 R] >>")
	obj("<< /Type /Font /Subtype /Type0 /BaseFont /Essai /Encoding /Identity-H /DescendantFonts [4 0 R] /ToUnicode 6 0 R >>")
	obj("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /Essai /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 5 0 R >>")
	obj("<< /Type /FontDescriptor /FontName /Essai /Flags 4 /FontBBox [0 0 500 700] /ItalicAngle 0 /Ascent 700 /Descent -200 /CapHeight 700 /StemV 80 >>")
	stream("1 beginbfchar\n<4141> <0061002000200020>\nendbfchar")
	for j := range 8 {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 8+2*j))
		content := "BT\n/F1 10 Tf\n(" + strings.Repeat("AA", (1<<20)-1) + ") Tj\nET\n"
		stream(content + strings.Repeat(" ", (6<<20)-len(content)))
	}
	// Le dernier flux inerte complète la taille sans modifier le texte extrait.
	const trailer = "trailer\n<< /Size 24 /Root 1 0 R >>\nstartxref\n%08d\n%%%%EOF\n"
	tail := len(fmt.Sprintf(trailer, 0)) + len("xref\n0 24\n") + 24*20
	overhead := len("23 0 obj\n<< /Length 0000000 >>\nstream\n\nendstream\nendobj\n")
	stream(strings.Repeat(" ", MaxOutput-b.Len()-tail-overhead))
	start := b.Len()
	b.WriteString("xref\n0 24\n0000000000 65535 f \n")
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&b, trailer, start)
	return b.Bytes()
}

func TestPicsParent(t *testing.T) {
	if file := os.Getenv("ALCHIDOCS_MESURE_PARENT"); file != "" {
		if !limitMemory() {
			t.Fatal("plafond non installé")
		}
		data, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		if filepath.Ext(file) == ".docx" {
			i, e := Preflight("charge.docx", data)
			if e != nil || i.bytes < maxText-4096 || len(i.members) != MaxEntries {
				t.Fatal(e)
			}
			t.Logf("Tri : %d octets, %d entrées, %d octets de texte", len(data), len(i.members), i.bytes)
		} else {
			i := inspection{}
			i.text.WriteString(strings.Repeat("a ", (1<<23)-8))
			i.bodyEnd = i.text.Len()
			if e := i.validate(t.Context(), data); !errors.Is(e, ErrLimit) {
				t.Fatal(e)
			}
			t.Logf("Validation : %d octets, %d octets de texte source", len(data), i.bodyEnd)
		}
		var m struct {
			Size, Faults                             uint32
			PeakWorkingSet, WorkingSet               uintptr
			PeakPaged, Paged, PeakNonPaged, NonPaged uintptr
			PagefileUsage, PeakPagefileUsage         uintptr
		}
		m.Size = uint32(unsafe.Sizeof(m))
		ok, _, e := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo").Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&m)), uintptr(m.Size))
		if ok == 0 || m.PeakWorkingSet == 0 || m.PeakPagefileUsage == 0 || m.PeakPagefileUsage >= hardMemoryCap {
			t.Fatal(e, m)
		}
		t.Logf("Pic résident %d octets, pic engagé %d octets", m.PeakWorkingSet, m.PeakPagefileUsage)
		return
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	for _, test := range []struct {
		name     string
		size     int
		makeData func(*testing.T) []byte
	}{{"tri.docx", MaxInput, fullArchive}, {"validation.pdf", MaxOutput, fullPDF}} {
		t.Run(test.name, func(t *testing.T) {
			data := test.makeData(t)
			if len(data) != test.size {
				t.Fatal(len(data), test.size)
			}
			file := filepath.Join(t.TempDir(), test.name)
			if e := os.WriteFile(file, data, 0600); e != nil {
				t.Fatal(e)
			}
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestPicsParent$", "-test.v")
			cmd.Env = append(os.Environ(), "ALCHIDOCS_MESURE_PARENT="+file)
			out, e := cmd.CombinedOutput()
			if e != nil {
				t.Fatal(e, string(out))
			}
			t.Log(string(out))
		})
	}
}
