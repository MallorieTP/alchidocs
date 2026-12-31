package ocr

import (
	"fmt"
	"image"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	base         = windows.NewLazySystemDLL("combase.dll")
	initialize   = base.NewProc("RoInitialize")
	uninitialize = base.NewProc("RoUninitialize")
	createString = base.NewProc("WindowsCreateString")
	deleteString = base.NewProc("WindowsDeleteString")
	rawString    = base.NewProc("WindowsGetStringRawBuffer")
	activation   = base.NewProc("RoGetActivationFactory")
)

// Les erreurs WinRT remontent à l'unique point de sortie de l'auxiliaire.
// Les libérations différées s'appliquent aussi aux lectures partielles.
func check(name string, hr uintptr) {
	if int32(hr) < 0 {
		panic(fmt.Errorf("%s : HRESULT 0x%08X", name, uint32(hr)))
	}
}
func guid(s string) *windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return &g
}

type object struct{ table *[20]uintptr }

// Les indices suivent les interfaces de Windows.winmd, après IInspectable (0 à 5).
//
//go:uintptrescapes
func (o *object) call(index int, args ...uintptr) {
	hr, _, _ := syscall.SyscallN(o.table[index], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	check(fmt.Sprintf("WinRT méthode %d", index), hr)
}
func (o *object) release() { syscall.SyscallN(o.table[2], uintptr(unsafe.Pointer(o))) }

//go:uintptrescapes
func (o *object) get(index int, args ...uintptr) *object {
	var out *object
	// append convertit le dernier argument avant l’appel. Garder son adresse
	// stable même si Go déplace la pile entre les deux opérations.
	var pin runtime.Pinner
	pin.Pin(&out)
	defer pin.Unpin()
	o.call(index, append(args, uintptr(unsafe.Pointer(&out)))...)
	if out == nil {
		panic("objet WinRT absent")
	}
	return out
}
func (o *object) query(id string) *object { return o.get(0, uintptr(unsafe.Pointer(guid(id)))) }
func hstring(s string) uintptr {
	data, err := windows.UTF16FromString(s)
	if err != nil {
		panic(err)
	}
	var h uintptr
	hr, _, _ := createString.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)-1), uintptr(unsafe.Pointer(&h)))
	check("WindowsCreateString", hr)
	return h
}
func free(h uintptr) { hr, _, _ := deleteString.Call(h); check("WindowsDeleteString", hr) }
func (o *object) text(index int) string {
	var h uintptr
	o.call(index, uintptr(unsafe.Pointer(&h)))
	defer free(h)
	var n uint32
	p, _, _ := rawString.Call(h, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return ""
	}
	// Copier le tampon natif avant de libérer la chaîne Windows.
	data := make([]uint16, n)
	if err := windows.ReadProcessMemory(windows.CurrentProcess(), p, (*byte)(unsafe.Pointer(&data[0])), uintptr(n)*2, nil); err != nil {
		panic(err)
	}
	return string(utf16.Decode(data))
}
func factory(name, id string) *object {
	h := hstring(name)
	defer free(h)
	var f *object
	hr, _, _ := activation.Call(h, uintptr(unsafe.Pointer(guid(id))), uintptr(unsafe.Pointer(&f)))
	if name == "Windows.Media.Ocr.OcrEngine" && int32(hr) < 0 {
		panic(activationFailure{uint32(hr)})
	}
	check("RoGetActivationFactory("+name+")", hr)
	return f
}

func native(fn func(int, func(*image.Gray) Result) Result) (res Result, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		if r := recover(); r != nil {
			if failure, ok := r.(activationFailure); ok {
				err = failure
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	hr, _, _ := initialize.Call(1)
	check("RoInitialize", hr)
	defer uninitialize.Call()
	statics := factory("Windows.Media.Ocr.OcrEngine", "5bffa85a-3384-3540-9940-699120d428a8")
	defer statics.release()
	var limit uint32
	statics.call(6, uintptr(unsafe.Pointer(&limit)))
	lf := factory("Windows.Globalization.Language", "9b0252ac-0c27-44f8-b792-9793fb66c63e")
	defer lf.release()
	tag := hstring("fr-FR")
	defer free(tag)
	lang := lf.get(6, tag)
	defer lang.release()
	var engine *object
	// IOcrEngineStatics.TryCreateFromLanguage, sans langue de secours.
	hr, _, _ = syscall.SyscallN(statics.table[9], uintptr(unsafe.Pointer(statics)), uintptr(unsafe.Pointer(lang)), uintptr(unsafe.Pointer(&engine)))
	if int32(hr) < 0 {
		return res, activationFailure{uint32(hr)}
	}
	if engine == nil {
		return res, Unavailable
	}
	defer engine.release()
	actual := engine.get(7)
	defer actual.release()
	if limit == 0 {
		return res, fmt.Errorf("limite de taille du moteur OCR invalide")
	}
	if !strings.EqualFold(actual.text(6), "fr-FR") {
		return res, Unavailable
	}
	return fn(int(limit), engine.read), nil
}

func (engine *object) read(im *image.Gray) Result {
	// IBufferByteAccess donne une zone appartenant à Windows. Chaque ligne est contiguë.
	bf := factory("Windows.Storage.Streams.Buffer", "71af914d-c10f-484b-bc50-14bc623b3a27")
	defer bf.release()
	size := uintptr(len(im.Pix))
	buf := bf.get(6, size)
	defer buf.release()
	buf.call(8, size)
	access := buf.query("905a0fef-bc53-11df-8c49-001e4fc686da")
	defer access.release()
	var data *byte
	access.call(3, uintptr(unsafe.Pointer(&data)))
	copy(unsafe.Slice(data, len(im.Pix)), im.Pix)
	sf := factory("Windows.Graphics.Imaging.SoftwareBitmap", "df0385db-672f-4a9d-806e-c2442f343e86")
	defer sf.release()
	const gray8 = 62
	bitmap := sf.get(9, uintptr(unsafe.Pointer(buf)), gray8, uintptr(im.Rect.Dx()), uintptr(im.Rect.Dy()))
	defer bitmap.release()
	// IAsyncOperation est interrogée par IAsyncInfo, sans rappel vers Go.
	op := engine.get(6, uintptr(unsafe.Pointer(bitmap)))
	defer op.release()
	info := op.query("00000036-0000-0000-c000-000000000046")
	defer info.release()
	return info.finish(op.result)
}

func (info *object) finish(read func() Result) Result {
	for {
		var status int32
		info.call(7, uintptr(unsafe.Pointer(&status)))
		if status == 0 {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		defer info.closeAsync()
		if status != 1 {
			var code uint32
			info.call(8, uintptr(unsafe.Pointer(&code)))
			check("RecognizeAsync", uintptr(code))
			panic("lecture interrompue")
		}
		return read()
	}
}

func (op *object) result() Result {
	result := op.get(8)
	defer result.release()
	var r Result
	var angle *object
	result.call(7, uintptr(unsafe.Pointer(&angle)))
	if angle != nil {
		defer angle.release()
		angle.call(6, uintptr(unsafe.Pointer(&r.Angle)))
	}
	lines := result.get(6)
	defer lines.release()
	lines.each(func(line *object) {
		words := line.get(6)
		defer words.release()
		words.each(func(word *object) {
			var box [4]float32
			word.call(6, uintptr(unsafe.Pointer(&box)))
			r.Words = append(r.Words, Word{word.text(7), float64(box[0]), float64(box[1]), float64(box[2]), float64(box[3])})
		})
	})
	return r
}

// IAsyncInfo.Close (asyncinfo.h). L'indice 9 annulerait l'opération.
func (info *object) closeAsync() { info.call(10) }

func (o *object) each(fn func(*object)) {
	var size uint32
	o.call(7, uintptr(unsafe.Pointer(&size)))
	for i := uint32(0); i < size; i++ {
		func() { item := o.get(6, uintptr(i)); defer item.release(); fn(item) }()
	}
}
