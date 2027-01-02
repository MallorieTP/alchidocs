package ocr

import (
	"fmt"
	"image"
	"strings"
	"syscall"
	"unsafe"

	"alchidocs/internal/winrt"
)

func native(fn func(int, func(*image.Gray) Result) Result) (res Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			if failure, ok := r.(winrt.Failure); ok && failure.Name == "RoGetActivationFactory(Windows.Media.Ocr.OcrEngine)" {
				err = activationFailure{failure.Code}
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	defer winrt.Initialize()()
	statics := winrt.Factory("Windows.Media.Ocr.OcrEngine", "5bffa85a-3384-3540-9940-699120d428a8")
	defer statics.Release()
	var limit uint32
	statics.Call(6, uintptr(unsafe.Pointer(&limit)))
	lf := winrt.Factory("Windows.Globalization.Language", "9b0252ac-0c27-44f8-b792-9793fb66c63e")
	defer lf.Release()
	tag := winrt.Hstring("fr-FR")
	defer winrt.Free(tag)
	lang := lf.Get(6, tag)
	defer lang.Release()
	var engine *winrt.Object
	// IOcrEngineStatics.TryCreateFromLanguage, sans langue de secours.
	hr, _, _ := syscall.SyscallN(statics.Table[9], uintptr(unsafe.Pointer(statics)), uintptr(unsafe.Pointer(lang)), uintptr(unsafe.Pointer(&engine)))
	if int32(hr) < 0 {
		return res, activationFailure{uint32(hr)}
	}
	if engine == nil {
		return res, Unavailable
	}
	defer engine.Release()
	actual := engine.Get(7)
	defer actual.Release()
	if limit == 0 {
		return res, fmt.Errorf("limite de taille du moteur OCR invalide")
	}
	if !strings.EqualFold(actual.Text(6), "fr-FR") {
		return res, Unavailable
	}
	return fn(int(limit), func(im *image.Gray) Result { return read(engine, im) }), nil
}

func read(engine *winrt.Object, im *image.Gray) Result {
	buf := winrt.Buffer(len(im.Pix))
	defer buf.Release()
	buf.Call(8, uintptr(len(im.Pix)))
	copy(buf.Bytes(), im.Pix)
	sf := winrt.Factory("Windows.Graphics.Imaging.SoftwareBitmap", "df0385db-672f-4a9d-806e-c2442f343e86")
	defer sf.Release()
	const gray8 = 62
	bitmap := sf.Get(9, uintptr(unsafe.Pointer(buf)), gray8, uintptr(im.Rect.Dx()), uintptr(im.Rect.Dy()))
	defer bitmap.Release()
	// IAsyncOperation est interrogée par IAsyncInfo, sans rappel vers Go.
	op := engine.Get(6, uintptr(unsafe.Pointer(bitmap)))
	defer op.Release()
	var r Result
	op.Wait("RecognizeAsync", func() { r = resultOf(op) })
	return r
}

func resultOf(op *winrt.Object) Result {
	result := op.Get(8)
	defer result.Release()
	var r Result
	var angle *winrt.Object
	result.Call(7, uintptr(unsafe.Pointer(&angle)))
	if angle != nil {
		defer angle.Release()
		angle.Call(6, uintptr(unsafe.Pointer(&r.Angle)))
	}
	lines := result.Get(6)
	defer lines.Release()
	each(lines, func(line *winrt.Object) {
		words := line.Get(6)
		defer words.Release()
		each(words, func(word *winrt.Object) {
			var box [4]float32
			word.Call(6, uintptr(unsafe.Pointer(&box)))
			r.Words = append(r.Words, Word{word.Text(7), float64(box[0]), float64(box[1]), float64(box[2]), float64(box[3])})
		})
	})
	return r
}

func each(o *winrt.Object, fn func(*winrt.Object)) {
	var size uint32
	o.Call(7, uintptr(unsafe.Pointer(&size)))
	for i := uint32(0); i < size; i++ {
		func() { item := o.Get(6, uintptr(i)); defer item.Release(); fn(item) }()
	}
}
