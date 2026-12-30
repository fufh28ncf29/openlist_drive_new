//go:build android || ios || (!linux && !darwin && !windows)

package tools

import "runtime"

func detectHardware(_ string) HardwareProfile {
	return HardwareProfile{
		TotalRAMBytes:  4 << 30,
		CacheFreeBytes: 10 << 30,
		CPUCount:       max(2, runtime.NumCPU()),
	}
}
