// Package winrt regroupe les appels COM des auxiliaires Windows.
package winrt

import (
	"fmt"
	"runtime"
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
	CreateString = base.NewProc("WindowsCreateString")
	deleteString = base.NewProc("WindowsDeleteString")
	rawString    = base.NewProc("WindowsGetStringRawBuffer")
	activation   = base.NewProc("RoGetActivationFactory")
)

// Les erreurs WinRT remontent à l'unique point de sortie de l'auxiliaire.
// Les libérations différées s'appliquent aussi aux lectures partielles.
func Check(name string, hr uintptr) {
	if int32(hr) < 0 {
		panic(Failure{name, uint32(hr)})
	}
}
func Guid(s string) *windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return &g
}

type Object struct{ Table *[20]uintptr }

// Les indices suivent les interfaces de Windows.winmd, après IInspectable (0 à 5).
//
//go:uintptrescapes
func (o *Object) Call(index int, args ...uintptr) {
	hr, _, _ := syscall.SyscallN(o.Table[index], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	Check(fmt.Sprintf("WinRT méthode %d", index), hr)
}
func (o *Object) Release() { syscall.SyscallN(o.Table[2], uintptr(unsafe.Pointer(o))) }

//go:uintptrescapes
func (o *Object) Get(index int, args ...uintptr) *Object {
	var out *Object
	// append convertit le dernier argument avant l’appel. Garder son adresse
	// stable même si Go déplace la pile entre les deux opérations.
	var pin runtime.Pinner
	pin.Pin(&out)
	defer pin.Unpin()
	o.Call(index, append(args, uintptr(unsafe.Pointer(&out)))...)
	if out == nil {
		panic("objet WinRT absent")
	}
	return out
}
func (o *Object) Query(id string) *Object { return o.Get(0, uintptr(unsafe.Pointer(Guid(id)))) }
func Hstring(s string) uintptr {
	data, err := windows.UTF16FromString(s)
	if err != nil {
		panic(err)
	}
	var h uintptr
	hr, _, _ := CreateString.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)-1), uintptr(unsafe.Pointer(&h)))
	Check("WindowsCreateString", hr)
	return h
}
func Free(h uintptr) { hr, _, _ := deleteString.Call(h); Check("WindowsDeleteString", hr) }
func (o *Object) Text(index int) string {
	var h uintptr
	o.Call(index, uintptr(unsafe.Pointer(&h)))
	defer Free(h)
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
func Factory(name, id string) *Object {
	h := Hstring(name)
	defer Free(h)
	var f *Object
	hr, _, _ := activation.Call(h, uintptr(unsafe.Pointer(Guid(id))), uintptr(unsafe.Pointer(&f)))
	Check("RoGetActivationFactory("+name+")", hr)
	return f
}

type Failure struct {
	Name string
	Code uint32
}

func (f Failure) Error() string { return fmt.Sprintf("%s : HRESULT 0x%08X", f.Name, f.Code) }

func Initialize() func() {
	runtime.LockOSThread()
	hr, _, _ := initialize.Call(1)
	if int32(hr) < 0 {
		runtime.UnlockOSThread()
		Check("RoInitialize", hr)
	}
	return func() { uninitialize.Call(); runtime.UnlockOSThread() }
}

var activate = base.NewProc("RoActivateInstance")

func New(name string) *Object {
	h := Hstring(name)
	defer Free(h)
	var out *Object
	hr, _, _ := activate.Call(h, uintptr(unsafe.Pointer(&out)))
	Check(name, hr)
	return out
}

func Buffer(size int) *Object {
	bf := Factory("Windows.Storage.Streams.Buffer", "71af914d-c10f-484b-bc50-14bc623b3a27")
	defer bf.Release()
	return bf.Get(6, uintptr(size))
}

// La zone appartient au tampon Windows, qui doit rester vivant pendant la copie.
func (buf *Object) Bytes() []byte {
	var size uint32
	buf.Call(7, uintptr(unsafe.Pointer(&size)))
	access := buf.Query("905a0fef-bc53-11df-8c49-001e4fc686da")
	defer access.Release()
	var data *byte
	access.Call(3, uintptr(unsafe.Pointer(&data)))
	return unsafe.Slice(data, int(size))
}

func (op *Object) Wait(name string, read func()) {
	info := op.Query("00000036-0000-0000-c000-000000000046")
	defer info.Release()
	info.Finish(name, read)
}

func (info *Object) Finish(name string, read func()) {
	for {
		var status int32
		info.Call(7, uintptr(unsafe.Pointer(&status)))
		if status == 0 {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		defer info.CloseAsync()
		if status != 1 {
			var code uint32
			info.Call(8, uintptr(unsafe.Pointer(&code)))
			Check(name, uintptr(code))
			panic("lecture interrompue")
		}
		read()
		return
	}
}

// IAsyncInfo.Close (asyncinfo.h). L'indice 9 annulerait l'opération.
func (info *Object) CloseAsync() { info.Call(10) }
