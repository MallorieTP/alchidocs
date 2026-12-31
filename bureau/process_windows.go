package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"alchidocs/internal/imgload"
	"github.com/itsgiahung/topdf"
	"golang.org/x/sys/windows"
)

// Le parent garde seul la poignée. Windows rattache l’auxiliaire dès sa
// création, sans intervalle pendant lequel il pourrait lancer un fils.
const jobList = 0x2000D // PROC_THREAD_ATTRIBUTE_JOB_LIST
const jobFlags = windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS | windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE

type child struct {
	windows.ProcessInformation
	job windows.Handle
}

func (c child) close() {
	windows.CloseHandle(c.job)
	windows.CloseHandle(c.Process)
}

func launch(exe string, input, output *os.File) (pi child, err error) {
	list, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return pi, err
	}
	defer list.Delete()
	pi.job, err = windows.CreateJobObject(nil, nil)
	if err != nil {
		return pi, err
	}
	defer func() {
		if err != nil {
			windows.CloseHandle(pi.job)
		}
	}()
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = jobFlags
	info.BasicLimitInformation.ActiveProcessLimit = 1
	info.ProcessMemoryLimit = hardMemoryCap
	if _, err = windows.SetInformationJobObject(pi.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return pi, err
	}
	if err = list.Update(jobList, unsafe.Pointer(&pi.job), unsafe.Sizeof(pi.job)); err != nil {
		return pi, err
	}
	handles := [2]windows.Handle{windows.Handle(input.Fd()), windows.Handle(output.Fd())}
	for _, h := range handles {
		if err = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return pi, err
		}
	}
	if err = list.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles)); err != nil {
		return pi, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = list.List()
	si.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
	si.StdInput, si.StdOutput = handles[0], handles[1]
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil || !strings.EqualFold(dir, `C:\Windows`) {
		return pi, errors.New("dossier Windows inattendu")
	}
	// Absence de LOCALAPPDATA : os.UserCacheDir échoue et le cache disque reste désactivé.
	env := utf16.Encode([]rune(fmt.Sprintf("SystemRoot=%s\x00WINDIR=%s\x00\x00", dir, dir)))
	err = windows.CreateProcess(windows.StringToUTF16Ptr(exe), windows.StringToUTF16Ptr(windows.ComposeCommandLine([]string{exe, aux})), nil, nil, true, windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_NO_WINDOW, &env[0], windows.StringToUTF16Ptr(dir), &si.StartupInfo, &pi.ProcessInformation)
	if err != nil {
		return pi, fmt.Errorf("CreateProcess : %w", err)
	}
	windows.CloseHandle(pi.Thread)
	return pi, nil
}

func serve() int {
	debug.SetMemoryLimit(imgload.SoftMemoryCap)
	timer := time.AfterFunc(timeout+5*time.Second, func() { os.Exit(2) })
	defer timer.Stop()
	if _, err := os.UserCacheDir(); err == nil || !strings.EqualFold(os.Getenv("WINDIR"), `C:\Windows`) {
		return 3
	}
	for _, k := range []string{"LOCALAPPDATA", "APPDATA", "USERPROFILE", "HOME", "TMP", "TEMP", "TMPDIR", "XDG_CACHE_HOME"} {
		if os.Getenv(k) != "" {
			return 3
		}
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	err := windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	if err != nil || info.BasicLimitInformation.LimitFlags&jobFlags != jobFlags || info.BasicLimitInformation.ActiveProcessLimit != 1 || info.ProcessMemoryLimit == 0 || uint64(info.ProcessMemoryLimit) > hardMemoryCap {
		return 5
	}
	if binary.Write(os.Stdout, binary.LittleEndian, uint64(info.ProcessMemoryLimit)) != nil {
		return 6
	}
	var length uint32
	if binary.Read(os.Stdin, binary.LittleEndian, &length) != nil || length == 0 || length > MaxInput {
		return 7
	}
	data := make([]byte, length)
	if _, err = io.ReadFull(os.Stdin, data); err != nil {
		return 8
	}
	go func() { var extra [1]byte; io.ReadFull(os.Stdin, extra[:]); os.Exit(2) }()
	// Le moteur détecte le format par le contenu, même en appel direct du tube.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	doc, err := inspect(ctx, "document.docx", data)
	if err != nil {
		return 11
	}
	data, err = doc.renderInput(data)
	if err != nil {
		return 11
	}
	missingFont := false
	opts := topdf.Options{MissingFont: func(string) { missingFont = true }}
	pdf, err := opts.Convert(ctx, data)
	if missingFont && len(pdf) >= MaxOutput {
		return 9
	}
	if missingFont {
		pdf = append([]byte{fontWarning}, pdf...)
	}
	if err != nil || len(pdf) > MaxOutput {
		return 9
	}
	if _, err = os.Stdout.Write(pdf); err != nil {
		return 10
	}
	return 0
}

func exchange(ctx context.Context, exe string, data []byte, observe func(windows.ProcessInformation)) ([]byte, error) {
	childIn, in, e := os.Pipe()
	if e != nil {
		return nil, e
	}
	defer in.Close()
	out, childOut, e := os.Pipe()
	if e != nil {
		childIn.Close()
		return nil, e
	}
	defer out.Close()
	pi, e := launch(exe, childIn, childOut)
	childIn.Close()
	childOut.Close()
	if e != nil {
		return nil, fmt.Errorf("démarrage isolé impossible (%w)", e)
	}
	defer pi.close()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			windows.TerminateProcess(pi.Process, 2)
		case <-stop:
		}
	}()
	defer func() { close(stop); <-done }()
	if observe != nil {
		observe(pi.ProcessInformation)
	}
	pdf, err := protocol(in, out, data)
	if err != nil {
		windows.TerminateProcess(pi.Process, 2)
	}
	status, waitErr := windows.WaitForSingleObject(pi.Process, 3000)
	var code uint32
	if ctx.Err() != nil {
		return nil, errors.New("délai dépassé ou conversion interrompue")
	}
	if status != windows.WAIT_OBJECT_0 || waitErr != nil || windows.GetExitCodeProcess(pi.Process, &code) != nil {
		return nil, errors.New("arrêt de l’auxiliaire non confirmé")
	}
	if err != nil {
		return nil, fmt.Errorf("%w (sortie %d)", err, code)
	}
	if code == 11 {
		return nil, refused("document Word non confirmé par l’auxiliaire")
	}
	if code != 0 {
		return nil, fmt.Errorf("conversion interrompue (sortie %d)", code)
	}
	return pdf, nil
}

func render(ctx context.Context, data []byte) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, errors.New("programme introuvable")
	}
	return exchange(ctx, exe, data, nil)
}
