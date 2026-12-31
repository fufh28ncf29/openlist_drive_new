package index

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

var ErrCursor = errors.New("cursor expired")

type dirFlight struct {
	done chan struct{}
	err  error
}

var (
	flightMu sync.Mutex
	flights  = map[string]*dirFlight{}
)

type Catalog struct {
	FreshSince time.Time
	DB         *store.Store
	Key        []byte
	Bus        *events.Bus
}

type Page struct {
	Items    []store.File `json:"items"`
	Next     *string      `json:"next"`
	Snapshot string       `json:"snapshot"`
}

func mapItems(dir string, items []openlist.Item, seen map[string]bool) ([]store.File, error) {
	entries := make([]store.File, 0, len(items))
	for _, item := range items {
		name := item.Name
		if name == "" || name == "." || name == ".." || strings.Contains(name, "/") || seen[name] || !files.Path("/"+name) {
			return nil, openlist.ErrUpstream
		}
		seen[name] = true
		f := store.File{ID: events.ID(), Path: path.Join(dir, name), Name: name, Kind: files.Kind(name)}
		if item.Directory {
			f.Kind = "folder"
		} else if item.Size >= 0 {
			v := strconv.FormatInt(item.Size, 10)
			f.Size = &v
		}
		if item.Modified != nil {
			v := item.Modified.UTC().Format("2006-01-02T15:04:05.000000000Z")
			f.Modified = &v
		}
		entries = append(entries, f)
	}
	return entries, nil
}

func (c Catalog) publishState(ctx context.Context, siteID, dir, request, next string) error {
	state, err := c.DB.Directory(ctx, siteID, dir)
	if err == nil && state.Snapshot != nil && *state.Snapshot == next && c.Bus != nil {
		_ = c.Bus.Publish("index.changed", request, state)
	}
	return err
}

// ScanPages makes each validated page usable by every center. Only the
// complete listing may prune missing catalog entries.
func (c Catalog) ScanPages(ctx context.Context, site store.Site, client openlist.Client, dir, request string, visit func([]store.File) error) error {
	old, err := c.DB.Directory(ctx, site.ID, dir)
	if err != nil {
		return err
	}
	prev := ""
	if old.Snapshot != nil {
		prev = *old.Snapshot
	}
	var entries []store.File
	seen := map[string]bool{}
	_, err = client.ListPages(ctx, dir, true, func(page int, items []openlist.Item, total int) error {
		if len(entries)+len(items) > total {
			return openlist.ErrUpstream
		}
		batch, err := mapItems(dir, items, seen)
		if err != nil {
			return err
		}
		for start := 0; start < len(batch); {
			end := min(len(batch), start+512)
			if start == 0 && page == 1 {
				end = min(len(batch), 96)
			}
			part := batch[start:end]
			next := events.ID()
			if err = c.DB.PublishScanPage(ctx, site, dir, prev, next, part, total); err != nil {
				return err
			}
			prev = next
			entries = append(entries, part...)
			if err = visit(part); err != nil {
				return err
			}
			start = end
		}
		return nil
	})
	if err != nil {
		return err
	}
	next := events.ID()
	if err = c.DB.Publish(ctx, site, dir, prev, next, entries); err != nil {
		return err
	}
	return c.publishState(ctx, site.ID, dir, request, next)
}

func (c Catalog) Refresh(ctx context.Context, site store.Site, client openlist.Client, dir, request string, force bool) error {
	old, err := c.DB.Directory(ctx, site.ID, dir)
	if err != nil {
		return err
	}
	if old.Complete && !force && !c.FreshSince.IsZero() {
		var updated time.Time
		if old.Updated != nil {
			updated, _ = time.Parse(time.RFC3339Nano, *old.Updated)
		}
		force = updated.Before(c.FreshSince)
	}
	if old.Complete && !force {
		return nil
	}
	items, err := client.List(ctx, dir, force)
	if err != nil {
		return err
	}
	entries, err := mapItems(dir, items, map[string]bool{})
	if err != nil {
		return err
	}
	prev := ""
	if old.Snapshot != nil {
		prev = *old.Snapshot
	}
	next := events.ID()
	if err := c.DB.Publish(ctx, site, dir, prev, next, entries); err != nil {
		return err
	}
	return c.publishState(ctx, site.ID, dir, request, next)
}

// RefreshBrowse optimizes interactive folder browsing for large directories:
//  1. Coalesces concurrent requests for the same directory via per-dir singleflight.
//  2. Serves cached non-root directories immediately on host restart (SWR) while revalidating asynchronously.
//  3. For huge uncached directories (>1000 items), publishes page 1 immediately and streams
//     remaining pages in the background, publishing index.changed after each page and upon completion.
func (c Catalog) RefreshBrowse(ctx, bgCtx context.Context, site store.Site, client openlist.Client, dir, request string, force bool) error {
	old, err := c.DB.Directory(ctx, site.ID, dir)
	if err != nil {
		return err
	}
	stale := false
	if old.Complete && !force && !c.FreshSince.IsZero() {
		var updated time.Time
		if old.Updated != nil {
			updated, _ = time.Parse(time.RFC3339Nano, *old.Updated)
		}
		stale = updated.Before(c.FreshSince)
	}
	if old.Complete && !force {
		if !stale {
			return nil
		}
		// Keep root "/" and previously empty directories synchronous after mount edits/restart
		// so newly added files appear immediately; serve non-empty cached subdirectories
		// instantly (SWR) while revalidating asynchronously.
		cachedCount, _ := strconv.Atoi(old.Count)
		if dir != "/" && cachedCount > 0 && bgCtx != nil {
			c.startBackgroundRefresh(bgCtx, site, client, dir, request, true)
			return nil
		}
		force = true
	}

	key := site.ID + "\x00" + dir
	flightMu.Lock()
	if existing, ok := flights[key]; ok {
		flightMu.Unlock()
		// If a progressive stream already persisted page 1, return immediately so the user sees items now.
		if !force && old.Snapshot != nil {
			return nil
		}
		select {
		case <-existing.done:
			if errors.Is(existing.err, store.ErrRevision) {
				return nil
			}
			return existing.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	fl := &dirFlight{done: make(chan struct{})}
	flights[key] = fl
	flightMu.Unlock()

	if bgCtx == nil {
		bgCtx = ctx
	}
	// Run streaming fetch in a goroutine detached from request cancellation once page 1 succeeds.
	firstReady := make(chan error, 1)
	go func() {
		var released atomic.Bool
		signalFirst := func(err error) {
			if released.CompareAndSwap(false, true) {
				firstReady <- err
			}
		}
		defer func() {
			flightMu.Lock()
			delete(flights, key)
			flightMu.Unlock()
			close(fl.done)
		}()

		streamCtx, cancel := context.WithTimeout(bgCtx, 10*time.Minute)
		defer cancel()
		// Before page 1 lands, also cancel if the interactive caller cancels.
		stopCaller := context.AfterFunc(ctx, func() {
			if !released.Load() {
				cancel()
			}
		})

		prev := ""
		if old.Snapshot != nil {
			prev = *old.Snapshot
		}
		seen := map[string]bool{}
		var allEntries []store.File
		streamed := false

		_, listErr := client.ListPages(streamCtx, dir, force, func(page int, pageItems []openlist.Item, total int) error {
			batch, mapErr := mapItems(dir, pageItems, seen)
			if mapErr != nil {
				return mapErr
			}
			allEntries = append(allEntries, batch...)
			// Multi-page huge uncached directory (>=500 items on page 1): publish page 1
			// immediately and stream remaining pages in the background.
			if total > len(allEntries) && (!force || !old.Complete) && (streamed || len(allEntries) >= 500) {
				streamed = true
				partialSnap := events.ID()
				if pErr := c.DB.PublishPartial(streamCtx, site, dir, partialSnap, batch, total); pErr != nil {
					return pErr
				}
				_ = c.publishState(streamCtx, site.ID, dir, request, partialSnap)
				if page == 1 {
					stopCaller()
					signalFirst(nil)
				}
			}
			return nil
		})
		stopCaller()
		if listErr != nil {
			fl.err = listErr
			signalFirst(listErr)
			return
		}
		next := events.ID()
		pubErr := c.DB.Publish(streamCtx, site, dir, prev, next, allEntries)
		if errors.Is(pubErr, store.ErrRevision) {
			// Another writer already published a fresh snapshot; if we streamed partial rows, retry once against latest.
			if streamed {
				latest, dErr := c.DB.Directory(streamCtx, site.ID, dir)
				if dErr == nil && latest.Snapshot != nil {
					pubErr = c.DB.Publish(streamCtx, site, dir, *latest.Snapshot, next, allEntries)
				}
			}
			if errors.Is(pubErr, store.ErrRevision) {
				pubErr = nil
			}
		}
		if pubErr != nil {
			fl.err = pubErr
			signalFirst(pubErr)
			return
		}
		_ = c.publishState(streamCtx, site.ID, dir, request, next)
		signalFirst(nil)
	}()

	select {
	case err := <-firstReady:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c Catalog) startBackgroundRefresh(bgCtx context.Context, site store.Site, client openlist.Client, dir, request string, force bool) {
	key := site.ID + "\x00" + dir
	flightMu.Lock()
	if _, ok := flights[key]; ok {
		flightMu.Unlock()
		return
	}
	fl := &dirFlight{done: make(chan struct{})}
	flights[key] = fl
	flightMu.Unlock()
	go func() {
		defer func() {
			flightMu.Lock()
			delete(flights, key)
			flightMu.Unlock()
			close(fl.done)
		}()
		rCtx, cancel := context.WithTimeout(bgCtx, 5*time.Minute)
		defer cancel()
		err := c.Refresh(rCtx, site, client, dir, request, force)
		if !errors.Is(err, store.ErrRevision) {
			fl.err = err
		}
	}()
}

func (c Catalog) cursor(q store.Query, snapshot string) string {
	mac := hmac.New(sha256.New, c.Key)
	_ = json.NewEncoder(mac).Encode(q)
	mac.Write([]byte(snapshot))
	return strconv.Itoa(q.Offset) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (c Catalog) List(ctx context.Context, q store.Query, cursor string) (Page, error) {
	if cursor != "" {
		prefix, _, ok := strings.Cut(cursor, ".")
		n, err := strconv.Atoi(prefix)
		if !ok || err != nil || n < 1 {
			return Page{}, ErrCursor
		}
		q.Offset = n
	}
	rows, snap, err := c.DB.Query(ctx, q)
	if err != nil {
		return Page{}, err
	}
	if cursor != "" && !hmac.Equal([]byte(cursor), []byte(c.cursor(q, snap))) {
		return Page{}, ErrCursor
	}
	page := Page{Items: rows, Snapshot: snap}
	if len(rows) > q.Limit {
		q.Offset += q.Limit
		next := c.cursor(q, snap)
		page.Next = &next
		page.Items = rows[:q.Limit]
	}
	for i := range page.Items {
		files.Describe(&page.Items[i])
	}
	return page, nil
}
