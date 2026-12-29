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
