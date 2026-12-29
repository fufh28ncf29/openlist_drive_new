//go:build openlist_real && !openlist_embedded

package kernel

// Desktop builds run the unmodified official OpenList prebuilt binary as a
// managed loopback child process instead of compiling OpenList from source.
func Default() Engine {
	return NewProcess(ResolveBinary())
}
