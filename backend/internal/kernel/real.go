//go:build openlist_real

package kernel

// The pinned integration must supply linkedOpenList() Host in a tagged file.
// A real build without that adapter must fail at link/compile time, never use Stub.
func Default() Engine { return Embedded{Host: linkedOpenList()} }
