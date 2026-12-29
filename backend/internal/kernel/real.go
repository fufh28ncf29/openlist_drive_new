//go:build openlist_real && openlist_embedded

package kernel

// Prefer the unmodified official OpenList binary when staged (desktop);
// otherwise run the full in-process OpenList host (iOS / Android / embedded tests).
func Default() Engine {
	if bin := ResolveBinary(); bin != "" {
		return NewProcess(bin)
	}
	return Embedded{Host: linkedOpenList()}
}
