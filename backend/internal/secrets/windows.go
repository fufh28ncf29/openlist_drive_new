//go:build windows

package secrets

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The wrapped profile key can be opened only by the same Windows user.
func platformKey(dir, id string) []byte {
	file := filepath.Join(dir, "vault.dpapi")
	b, err := os.ReadFile(file)
	first := os.IsNotExist(err)
	if first {
		b = make([]byte, 32)
		if _, err = rand.Read(b); err != nil {
			return nil
		}
	} else if err != nil || len(b) == 0 || len(b) > 65536 {
		return nil
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if first {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	data := unsafe.Slice(out.Data, out.Size)
	if first {
		if os.WriteFile(file, data, 0600) != nil {
			return nil
		}
		return b
	}
	defer clear(data)
	return append([]byte(nil), data...)
}
