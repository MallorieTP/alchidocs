package main

import (
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type measures struct {
	peak            uintptr
	writes, written uint64
	samples         int
	err             error
}

// Tables OWNER_PID : TCP/UDP, v4/v6, y compris les écoutes.
func connections(pid uint32) error {
	lib := windows.NewLazySystemDLL("iphlpapi.dll")
	for _, table := range []struct {
		name               string
		family, class, row int
	}{
		{"GetExtendedTcpTable", 2, 5, 24}, {"GetExtendedTcpTable", 23, 5, 56},
		{"GetExtendedUdpTable", 2, 1, 12}, {"GetExtendedUdpTable", 23, 1, 28},
	} {
		buf := make([]byte, 128<<10)
		size := uint32(len(buf))
		code, _, _ := lib.NewProc(table.name).Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(table.family), uintptr(table.class), 0)
		if code != 0 {
			return fmt.Errorf("%s : %d", table.name, code)
		}
		n := int(le.Uint32(buf))
		if n > (len(buf)-4)/table.row {
			return fmt.Errorf("table incomplète")
		}
		for j := 1; j <= n; j++ {
			if le.Uint32(buf[j*table.row:]) == pid {
				return fmt.Errorf("activité réseau %s IPv%d", table.name, table.family)
			}
		}
	}
	return nil
}

func monitor(pi windows.ProcessInformation) <-chan measures {
	done := make(chan measures, 1)
	self := windows.CurrentProcess()
	var h windows.Handle
	if err := windows.DuplicateHandle(self, pi.Process, self, &h, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		done <- measures{err: err}
		return done
	}
	go func() {
		defer windows.CloseHandle(h)
		var m measures
		defer func() { done <- m }()
		proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
		for {
			var counters struct {
				size, faults uint32
				peak         uintptr
				rest         [7]uintptr
			}
			counters.size = uint32(unsafe.Sizeof(counters))
			ok, _, err := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
			if ok == 0 {
				m.err = err
				return
			}
			m.peak = max(m.peak, counters.peak)
			status, e := windows.WaitForSingleObject(h, 0)
			if e != nil {
				m.err = e
				return
			}
			if status == 0 {
				// IO_COUNTERS.WriteTransferCount inclut les écritures dans le tube.
				var counters [6]uint64
				ok, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessIoCounters").Call(uintptr(h), uintptr(unsafe.Pointer(&counters[0])))
				if ok == 0 {
					m.err = err
					return
				}
				m.writes = counters[1]
				m.written = counters[4]
				return
			}
			if e = connections(pi.ProcessId); e != nil {
				m.err = e
				return
			}
			m.samples++
			time.Sleep(50 * time.Millisecond)
		}
	}()
	return done
}
