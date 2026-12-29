//go:build ios && cgo && drive_cgo

package main

/*
#cgo LDFLAGS: -framework AVKit -framework AVFoundation -framework CoreMedia -framework UIKit
#include <stdlib.h>
int drivePresent(const char *, long long);
*/
import "C"

import (
	"unsafe"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/httpapi"
)

func init() {
	httpapi.NativeLaunch = func(url string, ms int64) bool {
		str := C.CString(url)
		defer C.free(unsafe.Pointer(str))
		return C.drivePresent(str, C.longlong(ms)) != 0
	}
}

//export DrivePlayerProgress
func DrivePlayerProgress(url *C.char, ms, duration C.longlong, end C.int) {
	httpapi.NativeProgress(C.GoString(url), int64(ms), int64(duration), int(end))
}
