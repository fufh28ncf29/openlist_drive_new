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
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

var ErrCursor = errors.New("cursor expired")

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
	entries := make([]store.File, 0, len(items))
	seen := make(map[string]bool)
	for _, item := range items {
		name := item.Name
		if name == "" || name == "." || name == ".." || strings.Contains(name, "/") || seen[name] || !files.Path("/"+name) {
			return openlist.ErrUpstream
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
	prev := ""
	if old.Snapshot != nil {
		prev = *old.Snapshot
	}
	next := events.ID()
	if err := c.DB.Publish(ctx, site, dir, prev, next, entries); err != nil {
		return err
	}
	state, err := c.DB.Directory(ctx, site.ID, dir)
	if err == nil && state.Snapshot != nil && *state.Snapshot == next {
		_ = c.Bus.Publish("index.changed", request, state)
	}
	return err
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
