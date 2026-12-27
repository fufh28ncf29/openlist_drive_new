//go:build !windows && (!darwin || !cgo)

package secrets

func platformKey(dir, id string) []byte { return nil }
