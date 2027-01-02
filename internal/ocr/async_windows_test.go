package ocr

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"alchidocs/internal/imgload"
	"alchidocs/internal/winrt"
)

func TestFermetureAsync(t *testing.T) {
	var table [20]uintptr
	called := 0
	for _, index := range []int{9, 10} {
		table[index] = syscall.NewCallback(func(_ uintptr) uintptr { called = index; return 0 })
	}
	info := winrt.Object{Table: &table}
	info.CloseAsync()
	if called != 10 {
		t.Fatalf("IAsyncInfo : méthode %d au lieu de Close", called)
	}
}

func TestChaineLongueurWindows(t *testing.T) {
	var table [20]uintptr
	table[7] = syscall.NewCallback(func(_ uintptr, out *uintptr) uintptr {
		data := []uint16{'A', 0, 'B', 0xd83d, 0xde00}
		hr, _, _ := winrt.CreateString.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(out)))
		return hr
	})
	word := winrt.Object{Table: &table}
	if s := word.Text(7); s != "A\x00B😀" {
		t.Fatalf("Chaîne tronquée %q", s)
	}
}

func TestFinOperation(t *testing.T) {
	for _, status := range []int32{1, 3} {
		var table [20]uintptr
		var calls string
		table[7] = syscall.NewCallback(func(_ uintptr, out *int32) uintptr { *out = status; calls += "état "; return 0 })
		table[8] = syscall.NewCallback(func(_ uintptr, out *uint32) uintptr { *out = 0x80004005; calls += "erreur "; return 0 })
		table[9] = syscall.NewCallback(func(_ uintptr) uintptr { calls += "annulation"; return 0 })
		table[10] = syscall.NewCallback(func(_ uintptr) uintptr { calls += "fermeture"; return 0 })
		info := winrt.Object{Table: &table}
		var failure any
		func() {
			defer func() { failure = recover() }()
			info.Finish("RecognizeAsync", func() { calls += "résultat " })
		}()
		if status == 1 && (failure != nil || calls != "état résultat fermeture") || status == 3 && (!strings.Contains(fmt.Sprint(failure), "0x80004005") || calls != "état erreur fermeture") {
			t.Errorf("État %d, appels %q, erreur %v", status, calls, failure)
		}
	}
}

func TestTempsLecture(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_OCR") != "1" {
		t.Skip("lit du texte avec le moteur de Windows : mettez ALCHIDOCS_ESSAI_OCR=1 pour lancer cet essai")
	}
	data, err := os.ReadFile("../../testdata/scan.png")
	if err != nil {
		t.Fatal(err)
	}
	pages, err := imgload.Load(data, imgload.Original)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	start := time.Now()
	gray, err := grayPage(ctx, pages[0])
	if err != nil {
		t.Fatal(err)
	}
	split := time.Now()
	if _, err := exchange(ctx, gray); err != nil {
		t.Fatal(err)
	}
	t.Logf("Préparation %v, auxiliaire %v, total %v", split.Sub(start), time.Since(split), time.Since(start))
}
