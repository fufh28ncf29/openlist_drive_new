//go:build openlist_real

package kernel

// host/link.py supplies the pinned OpenList adapter in the build workspace.
func Default() Engine { return Embedded{Host: linkedOpenList()} }
