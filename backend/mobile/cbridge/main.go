//go:build cgo && drive_cgo

// Build with -buildmode=c-archive or c-shared. Each returned buffer belongs
// to the caller and must be released using DriveFree.
package main

/*
#include <stdlib.h>
*/
import "C"
import (
	"unsafe"

	"github.com/fufh28ncf29/openlist_drive_new/backend/mobile"
)

//export Start
func Start(dir *C.char) *C.char {
	if dir == nil {
		return nil
	}
	v, err := mobile.Start(C.GoString(dir))
	if err != nil {
		return nil
	}
	return C.CString(v)
}

//export Suspend
func Suspend() { mobile.Suspend() }

//export Resume
func Resume() { mobile.Resume() }

//export Stop
func Stop() C.int {
	if mobile.Stop() != nil {
		return 1
	}
	return 0
}

//export DriveFree
func DriveFree(v *C.char) { C.free(unsafe.Pointer(v)) }

func main() {}
