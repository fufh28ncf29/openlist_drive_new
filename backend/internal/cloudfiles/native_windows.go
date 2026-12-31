//go:build windows && amd64

package cloudfiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// x64 layout from the Windows SDK cfapi.h. Do not reuse these offsets on x86.
var (
	cld         = windows.NewLazySystemDLL("cldapi.dll")
	register    = cld.NewProc("CfRegisterSyncRoot")
	rootInfo    = cld.NewProc("CfGetSyncRootInfoByPath")
	connect     = cld.NewProc("CfConnectSyncRoot")
	disconnect  = cld.NewProc("CfDisconnectSyncRoot")
	createFiles = cld.NewProc("CfCreatePlaceholders")
	getInfo     = cld.NewProc("CfGetPlaceholderInfo")
	openLocked  = cld.NewProc("CfOpenFileWithOplock")
	closeLocked = cld.NewProc("CfCloseHandle")
	reference   = cld.NewProc("CfReferenceProtectedHandle")
	releaseRef  = cld.NewProc("CfReleaseProtectedHandle")
	rawHandle   = cld.NewProc("CfGetWin32HandleFromProtectedHandle")
	setPin      = cld.NewProc("CfSetPinState")
	hydrate     = cld.NewProc("CfHydratePlaceholder")
	dehydrate   = cld.NewProc("CfDehydratePlaceholder")
	execute     = cld.NewProc("CfExecute")
)

func Available() bool {
	for _, p := range []*windows.LazyProc{register, rootInfo, connect, disconnect, createFiles, getInfo, openLocked, closeLocked, reference, releaseRef, rawHandle, setPin, hydrate, dehydrate, execute} {
		if p.Find() != nil {
			return false
		}
	}
	return true
}

//go:uintptrescapes
func hr(p *windows.LazyProc, args ...uintptr) error {
	h, _, _ := p.Call(args...)
	if int32(h) < 0 {
		return fmt.Errorf("%s: 0x%08x", p.Name, uint32(h))
	}
	return nil
}

type registration struct {
	Size            uint32
	Name, Version   *uint16
	Identity        *byte
	IdentityLen     uint32
	FileIdentity    *byte
	FileIdentityLen uint32
	Provider        windows.GUID
}

type rootStandard struct {
	FileID   int64
	Policies [5]uint32
	Provider [512]uint16
	Length   uint32
	Identity [4096]byte
}

type standard struct {
	OnDisk, Validated, Modified, Properties int64
	Pin, InSync                             uint32
	FileID, RootID                          int64
	Length                                  uint32
	Identity                                [4096]byte
}

type placeholder struct {
	Name                                *uint16
	Created, Accessed, Written, Changed int64
	Attributes                          uint32
	Size                                int64
	Identity                            *byte
	Length, Flags, Result               uint32
	USN                                 int64
}

func directory(dir string, create bool) error {
	if create {
		if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	attr, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrConflict
	}
	return nil
}

func identify(dir *uint16, id string) (int64, error) {
	var info rootStandard
	err := hr(rootInfo, uintptr(unsafe.Pointer(dir)), 1, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), 0)
	if err != nil {
		return 0, err
	}
	if info.Length != uint32(len(id)) || string(info.Identity[:info.Length]) != id {
		return 0, ErrConflict
	}
	return info.FileID, nil
}

func Connect(dir, id string, create bool, fetch Fetch) (Root, error) {
	if !Available() {
		return nil, ErrUnavailable
	}
	if len(id) == 0 || len(id) > 128 || !filepath.IsAbs(dir) || fetch == nil {
		return nil, ErrConflict
	}
	if err := directory(filepath.Dir(dir), create); err != nil {
		return nil, err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	if create {
		if err := os.Mkdir(dir, 0700); err == nil {
			name, _ := windows.UTF16PtrFromString("OpenList Drive")
			ver, _ := windows.UTF16PtrFromString("1.0")
			key := []byte(id)
			reg := registration{Name: name, Version: ver, Identity: &key[0], IdentityLen: uint32(len(key)), Provider: windows.GUID{Data1: 0x637fa10c, Data2: 0x3615, Data3: 0x44ba, Data4: [8]byte{0xb9, 0x16, 0x17, 0x03, 0x8b, 0xa2, 0xed, 0x21}}}
			reg.Size = uint32(unsafe.Sizeof(reg))
			// FULL hydration, ALWAYS_FULL population. Track last writes, no hard links.
			policies := [6]uint32{24, 2, 3, 0x100, 0, 0}
			err = hr(register, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&reg)), uintptr(unsafe.Pointer(&policies)), 0)
			runtime.KeepAlive(reg)
			if err != nil {
				_ = os.Remove(dir) // only the new, empty directory
				return nil, err
			}
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return nil, ErrConflict
	}
	rootID, err := identify(p, id)
	if err != nil {
		return nil, err
	}
	return attach(dir, p, id, rootID, fetch)
}

func (r *connection) path(rel string, create bool) (string, error) {
	if !validRelative(rel) {
		return "", ErrConflict
	}
	p, err := windows.UTF16PtrFromString(r.dir)
	if err != nil {
		return "", err
	}
	if id, err := identify(p, r.id); err != nil || id != r.rootID {
		return "", ErrConflict
	}
	parts := strings.Split(rel, "/")
	current := r.dir
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		if err := directory(current, create); err != nil {
			return "", err
		}
	}
	return filepath.Join(current, parts[len(parts)-1]), nil
}

func (r *connection) Create(rel, identity string, size int64) error {
	full, err := r.path(rel, true)
	if err != nil {
		return err
	}
	if size == -1 {
		return directory(full, true)
	}
	if size < 0 || identity == "" || len(identity) > 4096 {
		return ErrConflict
	}
	if _, err := os.Lstat(full); err == nil {
		_, err = r.Inspect(rel, identity)
		return err
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(full))
	name, _ := windows.UTF16PtrFromString(filepath.Base(full))
	token := []byte(identity)
	file := placeholder{Name: name, Attributes: windows.FILE_ATTRIBUTE_NORMAL, Size: size, Identity: &token[0], Length: uint32(len(token)), Flags: 2}
	err = hr(createFiles, uintptr(unsafe.Pointer(dir)), uintptr(unsafe.Pointer(&file)), 1, 0, 0)
	runtime.KeepAlive(file)
	if err != nil {
		return err
	}
	if int32(file.Result) < 0 {
		return ErrConflict
	}
	return nil
}

func (r *connection) info(h windows.Handle, identity string) (Info, error) {
	var s standard
	if err := hr(getInfo, uintptr(h), 1, uintptr(unsafe.Pointer(&s)), unsafe.Sizeof(s), 0); err != nil {
		return Info{}, err
	}
	if s.RootID != r.rootID || s.Length == 0 || s.Length > uint32(len(s.Identity)) || string(s.Identity[:s.Length]) != identity || s.OnDisk < 0 {
		return Info{}, ErrConflict
	}
	return Info{OnDisk: s.OnDisk, Modified: s.Modified, Pinned: s.Pin == 1, Unpinned: s.Pin == 2, InSync: s.InSync == 1}, nil
}

func (r *connection) handle(rel string, edits bool) (windows.Handle, error) {
	full, err := r.path(rel, false)
	if err != nil {
		return 0, err
	}
	p, _ := windows.UTF16PtrFromString(full)
	access := uint32(windows.FILE_READ_ATTRIBUTES)
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if edits {
		access, share, flags = windows.GENERIC_READ, windows.FILE_SHARE_READ, 0
	}
	return windows.CreateFile(p, access, share, nil, windows.OPEN_EXISTING, flags, 0)
}

func (r *connection) Inspect(rel, identity string) (Info, error) {
	h, err := r.handle(rel, false)
	if err != nil {
		return Info{}, err
	}
	defer windows.CloseHandle(h)
	return r.info(h, identity)
}

func (r *connection) OpenEdits(rel, identity string) (*os.File, int64, error) {
	h, err := r.handle(rel, true)
	if err != nil {
		return nil, 0, err
	}
	// A cloud placeholder is a reparse point. Check the actual file and
	// length on the same non-write-shared handle as the provider identity.
	info, err := r.info(h, identity)
	var meta windows.ByHandleFileInformation
	if err != nil || !info.Dirty() || windows.GetFileInformationByHandle(h, &meta) != nil ||
		meta.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 || meta.NumberOfLinks != 1 || meta.FileSizeHigh >= 1<<31 {
		windows.CloseHandle(h)
		return nil, 0, ErrConflict
	}
	size := int64(meta.FileSizeHigh)<<32 | int64(meta.FileSizeLow)
	return os.NewFile(uintptr(h), rel), size, nil
}

func (r *connection) Change(rel, identity, action string, size int64) error {
	action, shell := strings.CutPrefix(action, "shell.")
	full, err := r.path(rel, false)
	if err != nil {
		return err
	}
	name, _ := windows.UTF16PtrFromString(full)
	var h windows.Handle
	flags := uintptr(2) // CF_OPEN_FILE_FLAG_WRITE_ACCESS
	if action == "release" {
		flags |= 1 // CF_OPEN_FILE_FLAG_EXCLUSIVE
	}
	if err := hr(openLocked, uintptr(unsafe.Pointer(name)), flags, uintptr(unsafe.Pointer(&h))); err != nil {
		return err
	}
	defer closeLocked.Call(uintptr(h))
	// The protected handle is opaque. Borrow the underlying Win32 handle
	// while holding a reference so an oplock break cannot close it mid-call.
	ok, _, _ := reference.Call(uintptr(h))
	if byte(ok) == 0 {
		return ErrConflict
	}
	defer releaseRef.Call(uintptr(h))
	raw, _, _ := rawHandle.Call(uintptr(h))
	if raw == 0 || raw == ^uintptr(0) {
		return ErrConflict
	}
	h = windows.Handle(raw)
	return change(action, size, func() (Info, error) {
		info, err := r.info(h, identity)
		if shell && (action == "release" && !info.Unpinned || action == "pin" && !info.Pinned) {
			return Info{}, ErrConflict
		}
		return info, err
	}, func(pin bool) error {
		state := uintptr(2)
		if pin {
			state = 1
		}
		if shell {
			return nil // Explorer already chose the pin state.
		}
		if err := hr(setPin, uintptr(h), state, 0, 0); err != nil {
			return err
		}
		r.lastPin.Store(strings.ToLower(rel), pinIntent(pin))
		return nil
	}, func() error {
		fn := hydrate
		if action == "release" {
			fn = dehydrate
		}
		return hr(fn, uintptr(h), 0, ^uintptr(0), 0, 0)
	})
}
