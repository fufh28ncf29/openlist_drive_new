//go:build windows && amd64

package cloudfiles

import (
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

func pinIntent(pin bool) string {
	if pin {
		return "pin"
	}
	return "release"
}

// Explorer changes the pin attribute independently of hydration. Watch the
// subtree, coalesce notifications and re-read attributes after the shell
// closes its handle. Never infer a deletion from a missing notification.
func (r *connection) Watch(onPin func(context.Context, string, string)) error {
	p, _ := windows.UTF16PtrFromString(r.dir)
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return err
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return err
	}
	changes := make(chan string, 1024)
	ready := make(chan error, 1)
	r.watchers.Add(2)
	go func() {
		defer r.watchers.Done()
		defer windows.CloseHandle(event)
		defer windows.CloseHandle(h)
		defer close(changes)
		buf := make([]byte, 64<<10)
		first := true
		for r.ctx.Err() == nil {
			ov := &windows.Overlapped{HEvent: event}
			_ = windows.ResetEvent(event)
			err := windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, windows.FILE_NOTIFY_CHANGE_ATTRIBUTES, nil, ov, 0)
			if errors.Is(err, windows.ERROR_IO_PENDING) {
				err = nil
			}
			if first {
				first = false
				ready <- err
			}
			if err != nil {
				return
			}
			stopped := make(chan struct{})
			stop := context.AfterFunc(r.ctx, func() {
				_ = windows.CancelIoEx(h, ov)
				close(stopped)
			})
			var n uint32
			err = windows.GetOverlappedResult(h, ov, &n, true)
			if !stop() {
				<-stopped
			}
			if err != nil {
				return
			}
			for b := buf[:n]; len(b) >= 12; {
				next := binary.LittleEndian.Uint32(b)
				length := binary.LittleEndian.Uint32(b[8:])
				if length%2 != 0 || length > uint32(len(b)-12) {
					break
				}
				if binary.LittleEndian.Uint32(b[4:]) == windows.FILE_ACTION_MODIFIED {
					name := make([]uint16, length/2)
					for i := range name {
						name[i] = binary.LittleEndian.Uint16(b[12+2*i:])
					}
					rel := filepath.ToSlash(windows.UTF16ToString(name))
					select {
					case changes <- rel:
					case <-r.ctx.Done():
						return
					}
				}
				if next < 12 || next > uint32(len(b)) {
					break
				}
				b = b[next:]
			}
		}
	}()
	go func() {
		defer r.watchers.Done()
		tick := time.NewTicker(350 * time.Millisecond)
		defer tick.Stop()
		pending := map[string]bool{}
		for {
			select {
			case <-r.ctx.Done():
				return
			case rel, ok := <-changes:
				if !ok {
					return
				}
				pending[rel] = true
			case <-tick.C:
				for rel := range pending {
					delete(pending, rel)
					if r.ctx.Err() != nil {
						return
					}
					full, err := r.path(rel, false)
					if err != nil {
						continue
					}
					p, _ := windows.UTF16PtrFromString(full)
					attr, err := windows.GetFileAttributes(p)
					if err != nil || attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
						continue
					}
					const pinned, unpinned = 0x80000, 0x100000
					key := strings.ToLower(rel)
					if attr&(pinned|unpinned) == 0 {
						r.lastPin.Delete(key)
						continue
					}
					action := pinIntent(attr&pinned != 0)
					if previous, _ := r.lastPin.Swap(key, action); previous != action {
						onPin(r.ctx, rel, action)
					}
				}
			}
		}
	}()
	return <-ready
}
