//go:build windows && amd64

package cloudfiles

import (
	"context"
	"io"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Cloud Filter ABI passes pointers that are valid only until return.
// Copy the request and its identity before starting remote I/O.
type callbackInfo struct {
	Size                   uint32
	Connection             int64
	Context, Volume, Drive uintptr
	Serial                 uint32
	RootID                 int64
	Root                   *byte
	RootSize               uint32
	FileID, FileSize       int64
	Identity               *byte
	Length                 uint32
	Path                   uintptr
	Transfer               int64
	Priority               byte
	Correlation, Process   uintptr
	Request                int64
}

type callbackParameters struct {
	Size, Reserved, Flags uint32
	Offset, Length        int64
}

type operation struct {
	Size, Type           uint32
	Connection, Transfer int64
	Correlation, Status  uintptr
	Request              int64
}

type transferData struct {
	Size, Reserved, Flags, Status uint32
	Buffer                        *byte
	Offset, Length                int64
}

type connection struct {
	dir, id     string
	rootID, key int64
	fetch       Fetch
	ctx         context.Context
	stop        context.CancelFunc
	requests    sync.Map
	watchers    sync.WaitGroup
	lastPin     sync.Map
}

type callback struct {
	kind uint32
	fn   uintptr
}

var (
	connections sync.Map
	callbacks   = [...]callback{
		{0, windows.NewCallback(fetchData)},
		{2, windows.NewCallback(cancelFetch)},
		{0xffffffff, 0},
	}
)

func attach(dir string, p *uint16, id string, rootID int64, fetch Fetch) (*connection, error) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &connection{dir: dir, id: id, rootID: rootID, fetch: fetch, ctx: ctx, stop: cancel}
	if err := hr(connect, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&callbacks[0])), 0, 0, uintptr(unsafe.Pointer(&r.key))); err != nil {
		cancel()
		return nil, err
	}
	connections.Store(r.key, r)
	return r, nil
}

func (r *connection) Close() {
	r.stop()
	r.watchers.Wait()
	connections.Delete(r.key)
	disconnect.Call(uintptr(r.key))
}

func cancelFetch(in *callbackInfo, _ *callbackParameters) uintptr {
	if v, ok := connections.Load(in.Connection); ok {
		if cancel, found := v.(*connection).requests.Load([2]int64{in.Transfer, in.Request}); found {
			cancel.(context.CancelFunc)()
		}
	}
	return 0
}

func (op *operation) send(offset, length int64, data []byte) error {
	t := transferData{Offset: offset, Length: length}
	t.Size = uint32(unsafe.Sizeof(t))
	if len(data) == 0 {
		t.Status = 0xc000cf01 // STATUS_CLOUD_FILE_PROVIDER_NOT_RUNNING
	} else {
		t.Buffer = &data[0]
	}
	return hr(execute, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&t)))
}

func fetchData(in *callbackInfo, p *callbackParameters) uintptr {
	op := operation{Connection: in.Connection, Transfer: in.Transfer, Request: in.Request}
	op.Size = uint32(unsafe.Sizeof(op))
	start, length := p.Offset, p.Length
	v, ok := connections.Load(in.Connection)
	if !ok || in.RootID != v.(*connection).rootID || in.Identity == nil || in.Length == 0 || in.Length > 4096 || start < 0 || length <= 0 || length > in.FileSize-start {
		_ = op.send(start, length, nil)
		return 0
	}
	r := v.(*connection)
	token := string(unsafe.Slice(in.Identity, int(in.Length)))
	key := [2]int64{op.Transfer, op.Request}
	ctx, cancel := context.WithCancel(r.ctx)
	r.requests.Store(key, cancel)
	go func() {
		defer cancel()
		defer r.requests.Delete(key)
		body, err := r.fetch(ctx, token, start, length)
		if err != nil {
			_ = op.send(start, length, nil)
			return
		}
		defer body.Close()
		buf := make([]byte, min(length, 1<<20))
		for length > 0 {
			chunk := buf[:min(length, int64(len(buf)))]
			if _, err := io.ReadFull(body, chunk); err != nil || ctx.Err() != nil {
				_ = op.send(start, length, nil)
				return
			}
			n := int64(len(chunk))
			if op.send(start, n, chunk) != nil {
				return
			}
			start, length = start+n, length-n
		}
	}()
	return 0
}
