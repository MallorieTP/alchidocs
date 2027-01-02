package rendu

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"

	"alchidocs/internal/imgload"
	"alchidocs/internal/winrt"
)

func catchNative(err *error) {
	if v := recover(); v != nil {
		*err = ErrUnreadable
		if f, ok := v.(winrt.Failure); ok {
			switch f.Code {
			case 0x8007052e, 0x80070056:
				*err = ErrEncrypted
			case 0x8007000e:
				*err = imgload.ErrMemory
			}
		}
	}
}

// Les positions suivent Windows.Data.Pdf et Windows.Storage.Streams dans Windows.winmd.
func native(pdf []byte, o Options, serve func(int, func(int) ([]byte, error)) error) (err error) {
	defer catchNative(&err)
	defer winrt.Initialize()()

	src := stream()
	defer src.Release()
	writePDF(src, pdf)
	factory := winrt.Factory("Windows.Data.Pdf.PdfDocument", "433a0b5f-c007-4788-90f2-08143d922599")
	defer factory.Release()
	load := factory.Get(8, uintptr(unsafe.Pointer(src)))
	defer load.Release()
	var doc *winrt.Object
	load.Wait("LoadFromStreamAsync", func() { doc = load.Get(8) })
	defer doc.Release()
	var protected byte
	doc.Call(8, uintptr(unsafe.Pointer(&protected)))
	if protected != 0 {
		return ErrEncrypted
	}
	var count uint32
	doc.Call(7, uintptr(unsafe.Pointer(&count)))
	if count == 0 {
		return ErrUnreadable
	}
	if count > maxPages {
		return ErrTooBig
	}
	return serve(int(count), func(n int) ([]byte, error) { return renderPage(doc, n, o) })
}

func renderPage(doc *winrt.Object, page int, o Options) (data []byte, err error) {
	defer catchNative(&err)
	p := doc.Get(6, uintptr(page-1))
	defer p.Release()
	closer := p.Query("30d5a829-7fa4-4026-83bb-d75bae4ea99e")
	defer closer.Release()
	defer closer.Call(6) // IClosable.Close

	// Size est la page visible après rotation et recadrage, en 96es de pouce.
	var size [2]float32
	p.Call(10, uintptr(unsafe.Pointer(&size)))
	w := math.Round(float64(size[0]) * float64(o.DPI) / 96)
	h := math.Round(float64(size[1]) * float64(o.DPI) / 96)
	if !(w >= 1 && h >= 1 && w*h <= MaxPixels && w <= 65535 && h <= 65535) {
		return nil, ErrPixels
	}
	options := winrt.New("Windows.Data.Pdf.PdfPageRenderOptions")
	defer options.Release()
	scale := displayScale()
	dw, dh := math.Ceil(w/scale), math.Ceil(h/scale)
	if math.Ceil(dw*scale)*math.Ceil(dh*scale) > MaxPixels {
		return nil, ErrPixels
	}
	options.Call(9, uintptr(dw))
	options.Call(11, uintptr(dh))
	options.Call(13, 0xffffffff) // blanc opaque
	options.Call(15, 1)          // ne pas substituer les couleurs de contraste du bureau
	dst := stream()
	defer dst.Release()
	op := p.Get(7, uintptr(unsafe.Pointer(dst)), uintptr(unsafe.Pointer(options)))
	defer op.Release()
	op.Wait("RenderToStreamAsync", func() { op.Call(8) })
	raw, err := readPNG(dst)
	if err != nil {
		return nil, err
	}

	return encode(raw, int(w), int(h), o)
}

// Windows multiplie les dimensions de destination par l'échelle du système.
// Avec la virtualisation du bureau, GetDpiForSystem renverrait toujours 96.
func displayScale() float64 {
	user := windows.NewLazySystemDLL("user32.dll")
	set := user.NewProc("SetThreadDpiAwarenessContext")
	dpi := user.NewProc("GetDpiForSystem")
	if set.Find() != nil || dpi.Find() != nil {
		return 1
	}
	old, _, _ := set.Call(^uintptr(1)) // DPI_AWARENESS_CONTEXT_SYSTEM_AWARE
	if old != 0 {
		defer set.Call(old)
	}
	n, _, _ := dpi.Call()
	return max(1, float64(n)/96)
}

func stream() *winrt.Object {
	obj := winrt.New("Windows.Storage.Streams.InMemoryRandomAccessStream")
	defer obj.Release()
	return obj.Query("905a0fe1-bc53-11df-8c49-001e4fc686da")
}

// Les positions dans IRandomAccessStream sont des entiers de 64 bits.
func atStart(s *winrt.Object, index int) *winrt.Object {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return s.Get(index, 0, 0)
	}
	return s.Get(index, 0)
}

func writePDF(s *winrt.Object, pdf []byte) {
	dst := atStart(s, 9)
	defer dst.Release()
	buf := winrt.Buffer(len(pdf))
	defer buf.Release()
	buf.Call(8, uintptr(len(pdf)))
	copy(buf.Bytes(), pdf)
	op := dst.Get(6, uintptr(unsafe.Pointer(buf)))
	defer op.Release()
	var n uint32
	op.Wait("WriteAsync", func() { op.Call(10, uintptr(unsafe.Pointer(&n))) })
	if int(n) != len(pdf) {
		panic(ErrUnreadable)
	}
}

func readPNG(s *winrt.Object) ([]byte, error) {
	var size uint64
	s.Call(6, uintptr(unsafe.Pointer(&size)))
	if size == 0 || size > maxImage {
		return nil, ErrTooBig
	}
	src := atStart(s, 8)
	defer src.Release()
	buf := winrt.Buffer(int(size))
	defer buf.Release()
	op := src.Get(6, uintptr(unsafe.Pointer(buf)), uintptr(size), 0)
	defer op.Release()
	var result *winrt.Object
	op.Wait("ReadAsync", func() { result = op.Get(10) })
	defer result.Release()
	b := result.Bytes()
	if len(b) != int(size) {
		return nil, ErrUnreadable
	}
	return append([]byte(nil), b...), nil
}
