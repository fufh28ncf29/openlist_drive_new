//go:build (linux && !android) || (darwin && !ios)

package tools

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func detectHardware(cacheDir string) HardwareProfile {
	hw := HardwareProfile{
		TotalRAMBytes:  16 << 30,
		CacheFreeBytes: 50 << 30,
		CPUCount:       max(2, runtime.NumCPU()),
	}
	if runtime.GOOS == "linux" {
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil && kb > 0 {
							hw.TotalRAMBytes = kb * 1024
						}
					}
					break
				}
			}
		}
	} else if runtime.GOOS == "darwin" {
		if out, err := exec.Command("/usr/sbin/sysctl", "-n", "hw.memsize").Output(); err == nil {
			if n, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64); err == nil && n > 512<<20 {
				hw.TotalRAMBytes = n
			}
		}
	}
	if cacheDir != "" {
		var st syscall.Statfs_t
		if err := syscall.Statfs(cacheDir, &st); err == nil && st.Bsize > 0 {
			hw.CacheFreeBytes = st.Bavail * uint64(st.Bsize)
		}
	}
	return hw
}
