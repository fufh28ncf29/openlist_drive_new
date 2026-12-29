// Package runtime composes the same local service for both launchers.
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/diagnostics"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/kernel"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/kernel/ios"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/httpapi"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type Bootstrap struct {
	BaseURL    string `json:"baseUrl"`
	WSURL      string `json:"wsUrl"`
	InstanceID string `json:"instanceId"`
	Token      string `json:"token"`
	APIVersion string `json:"apiVersion"`
}

type config struct {
	PrivateWorkspace bool              `json:"privateWorkspace"`
	RootPaths        map[string]string `json:"rootPaths"`
	Origins          []string          `json:"origins"`
	Roots            []httpapi.Root    `json:"roots"`
}

func load(dir string) (config, error) {
	var c config
	raw, err := os.ReadFile(filepath.Join(dir, "runtime.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if len(raw) > 1<<20 || wire.Object(raw, &c) != nil {
		return c, errors.New("invalid runtime.json")
	}
	for _, o := range c.Origins {
		u, err := url.Parse(o)
		if err != nil || u.Host == "" || u.User != nil || u.Scheme+"://"+u.Host != o ||
			!slices.Contains([]string{"http", "https", "tauri", "app"}, u.Scheme) {
			return c, errors.New("invalid origin")
		}
	}
	// Resolve relative to the current app sandbox on every launch. Never
	// expose the profile, SQLite files or adjacent host directories.
	if c.PrivateWorkspace {
		const id = "app-workspace"
		folder := filepath.Join(dir, "workspace")
		if e := os.Mkdir(folder, 0700); e != nil && !os.IsExist(e) {
			return c, e
		}
		if fi, e := os.Lstat(folder); e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return c, errors.New("invalid workspace directory")
		}
		if c.RootPaths == nil {
			c.RootPaths = make(map[string]string)
		}
		if _, ok := c.RootPaths[id]; ok {
			return c, errors.New("reserved workspace id")
		}
		c.RootPaths[id] = folder
		c.Roots = append(c.Roots, httpapi.Root{ID: id, Label: "应用文件夹", Writable: true})
	}
	seen := map[string]bool{}
	for _, v := range c.Roots {
		if v.ID == "" || v.Label == "" || seen[v.ID] {
			return c, errors.New("invalid root")
		}
		seen[v.ID] = true
	}
	return c, nil
}

type Runtime struct {
	phase       atomic.Uint32
	Info        Bootstrap
	lock        *os.File
	db          *store.Store
	bus         *events.Bus
	stopWorkers func()
	server      *http.Server
	engine      kernel.Engine
	health      atomic.Value
	cancel      context.CancelFunc
	suspended   atomic.Bool
	booted      chan struct{}
	Done        chan struct{}
	once        sync.Once
	stopErr     error
}

func Start(dir string) (*Runtime, error) { return StartWith(dir, kernel.Default()) }

func StartWith(dir string, e kernel.Engine) (*Runtime, error) {
	if !filepath.IsAbs(dir) || e == nil {
		return nil, errors.New("absolute data directory and kernel required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "drive.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("profile locked: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			lock.Close()
		}
	}()
	cfg, err := load(dir)
	if err != nil {
		return nil, err
	}
	db, err := store.Open(context.Background(), filepath.Join(dir, "drive.db"))
	if err != nil {
		return nil, err
	}
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	coreDir := filepath.Join(dir, "OpenList")
	if err = os.MkdirAll(coreDir, 0700); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	host := listener.Addr().String()
	info := Bootstrap{"http://" + host + "/v1", "ws://" + host + "/v1/events", events.ID(), events.ID(), "v1"}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runtime{Info: info, lock: lock, db: db, bus: events.New(info.InstanceID), engine: e, cancel: cancel, booted: make(chan struct{}), Done: make(chan struct{})}
	r.health.Store(kernel.Health{State: "starting", Stage: "bootstrap"})
	_, stub := e.(kernel.Stub)
	handler, err := httpapi.New(httpapi.Config{DataDir: dir, RootPaths: cfg.RootPaths, Host: host, Token: info.Token, Instance: info.InstanceID, Origins: cfg.Origins, Roots: cfg.Roots, Store: db, Bus: r.bus, Health: r.Health, LocalKernel: !stub, Suspended: r.suspended.Load})
	if err != nil {
		cancel()
		listener.Close()
		r.bus.Close()
		return nil, err
	}
	r.stopWorkers = handler.Close
	r.server = &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	ok = true
	go func() {
		defer close(r.booted)
		r.note("api_listening")
		report := func(h kernel.Health) {
			if ctx.Err() != nil {
				return
			}
			if h.State == "ready" {
				if link, ok := e.(interface{ Connection() (string, string) }); ok {
					endpoint, token := link.Connection()
					if err := handler.AttachLocal(ctx, endpoint, token); err != nil {
						h = kernel.Health{State: "failed", Stage: "local_auth_failed"}
					}
				}
			}
			r.health.Store(h)
			r.note(h.State + "/" + h.Stage)
			_ = r.bus.Publish("kernel.changed", "", h)
		}
		if err := e.Start(ctx, coreDir, report); err != nil {
			stage := "initialization_failed"
			if errors.Is(err, ios.ErrPrepare) {
				stage = "profile_preflight"
			}
			report(kernel.Health{State: "failed", Stage: stage})
		}
	}()
	go func() {
		if err := r.server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			_ = r.Stop()
		}
	}()
	return r, nil
}

func (r *Runtime) Health() kernel.Health { return r.health.Load().(kernel.Health) }

func (r *Runtime) note(stage string) {
	if r.db == nil {
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	entry := diagnostics.Log{At: time.Now().UTC(), Level: "info", Module: "runtime", Message: fmt.Sprintf("%s %s heap=%dKiB", runtime.GOOS, stage, m.Alloc/1024)}
	id := fmt.Sprint(r.phase.Add(1) % 32)
	_ = r.db.Batch(ctx, store.Change{Bucket: "runtime-log", ID: id, Value: entry})
}

func (r *Runtime) Suspend() {
	if !r.suspended.Swap(true) {
		r.note("suspend")
	}
}

func (r *Runtime) Resume() {
	if r.suspended.Swap(false) {
		r.note("resume")
	}
}

func (r *Runtime) Stop() error {
	r.once.Do(func() {
		defer close(r.Done)
		r.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		r.stopWorkers()
		r.bus.Close()
		err := r.server.Shutdown(ctx)
		if err != nil {
			_ = r.server.Close()
		}
		select {
		case <-r.booted:
			err = errors.Join(err, r.engine.Stop(ctx))
		case <-ctx.Done():
			err = errors.Join(err, ctx.Err())
		}
		r.stopErr = errors.Join(err, r.db.Close(), r.lock.Close())
	})
	return r.stopErr
}

func (b Bootstrap) JSON() (string, error) {
	data, err := json.Marshal(b)
	return string(data), err
}
