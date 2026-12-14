package api

import (
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var syKernel32 = windows.NewLazySystemDLL("kernel32.dll")
var syGetSystemTimes = syKernel32.NewProc("GetSystemTimes")
var syGlobalMemoryStatus = syKernel32.NewProc("GlobalMemoryStatusEx")

func sampleSYSystem() sySystemSample {
	var idle, kernel, user uint64
	ok, _, _ := syGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)),
	)
	return sySystemSample{total: kernel + user, idle: idle, hasCPU: ok != 0}
}

func sySystemMemory() *syUsage {
	var status struct {
		length, load              uint32
		total, available          uint64
		pageTotal, pageFree       uint64
		virtualTotal, virtualFree uint64
		extendedVirtual           uint64
	}
	status.length = uint32(unsafe.Sizeof(status))
	ok, _, _ := syGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 {
		return nil
	}
	return makeSYUsage(status.total, status.available)
}

func syDiskUsage(folder string) *syUsage {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return nil
	}
	name, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return nil
	}
	var total, free uint64
	if err := windows.GetDiskFreeSpaceEx(name, nil, &total, &free); err != nil {
		return nil
	}
	return makeSYUsage(total, free)
}
