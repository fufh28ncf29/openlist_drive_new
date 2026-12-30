//go:build windows

package tools

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func detectHardware(cacheDir string) HardwareProfile {
	hw := HardwareProfile{
		TotalRAMBytes:  16 << 30,
		CacheFreeBytes: 50 << 30,
		CPUCount:       max(2, runtime.NumCPU()),
	}
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	if proc := k32.NewProc("GlobalMemoryStatusEx"); proc.Find() == nil {
		var ms memoryStatusEx
		ms.Length = uint32(unsafe.Sizeof(ms))
		if r1, _, _ := proc.Call(uintptr(unsafe.Pointer(&ms))); r1 != 0 && ms.TotalPhys > 512<<20 {
			hw.TotalRAMBytes = ms.TotalPhys
		}
	}
	if cacheDir != "" {
		if ptr, err := syscall.UTF16PtrFromString(cacheDir); err == nil {
			var free, total, totalFree uint64
			if windows.GetDiskFreeSpaceEx(ptr, &free, &total, &totalFree) == nil && free > 0 {
				hw.CacheFreeBytes = free
			}
		}
	}
	return hw
}
