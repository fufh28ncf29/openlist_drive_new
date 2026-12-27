//go:build !openlist_real

package kernel

func Default() Engine { return Stub{} }
