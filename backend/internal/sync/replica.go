package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

var devicePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var entryPattern = regexp.MustCompile(`^drive-meta-([A-Za-z0-9_-]{1,64})-([0-9]{20})\.json$`)

func ValidReplica(v store.ReplicaInput) bool {
	if !devicePattern.MatchString(v.Device) || v.Root.Site == "" || !files.Path(v.Root.Path) {
		return false
	}
	for _, scope := range v.Scopes {
		if !One(scope, "favorites", "preferences", "tags", "progress", "playlists", "highlights", "watched") {
			return false
		}
	}
	return true
}

func deltaBytes(ctx context.Context, c openlist.Client, p string) ([]byte, error) {
	res, err := c.Stream(ctx, p, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if err != nil || len(b) > 1<<20 {
		return nil, openlist.ErrUpstream
	}
	return b, nil
}

// One immutable object per device sequence. Reconcile a lost upload response
// by comparing the existing object, never by incrementing a second sequence.
func Replicate(ctx context.Context, db *store.Store, bus *events.Bus, c openlist.Client, cfg store.ReplicaConfig, report jobs.Report) error {
	r := cfg.Public
	list, err := c.List(ctx, r.Root.Path, true)
	if err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	exists := map[string]bool{}
	peers, err := store.All[store.Peer](ctx, db, "peers:"+cfg.Space)
	if err != nil {
		return err
	}
	seen := map[string]uint64{}
	for _, p := range peers {
		seen[p.Device], _ = strconv.ParseUint(p.Through, 10, 64)
	}
	for _, item := range list {
		match := entryPattern.FindStringSubmatch(item.Name)
		if item.Directory || match == nil {
			continue
		}
		exists[item.Name] = true
		if match[1] == r.Device {
			continue
		}
		n, err := strconv.ParseUint(match[2], 10, 64)
		if err != nil || n == 0 {
			return jobs.Conflict
		}
		if n <= seen[match[1]] {
			continue
		}
		b, err := deltaBytes(ctx, c, path.Join(r.Root.Path, item.Name))
		if err != nil {
			return err
		}
		var d store.Delta
		if json.Unmarshal(b, &d) != nil || d.Device != match[1] || d.Seq != n || d.Key == "" || d.At.IsZero() || d.At.After(time.Now().Add(10*time.Minute)) {
			return jobs.Conflict
		}
		if d.Scope == "favorites" && !files.Path(d.Key) {
			return jobs.Conflict
		}
		changed, err := db.Replay(ctx, cfg, d)
		if err != nil {
			return err
		}
		seen[d.Device] = n
		if changed {
			switch d.Scope {
			case "preferences":
				settings, err := db.Settings(ctx)
				if err != nil {
					return err
				}
				_ = bus.Publish("settings.changed", "", map[string]string{"id": "settings", "op": "upsert", "rev": settings.Rev})
			case "playlists":
				_ = bus.Publish("music.playlist.changed", "", map[string]string{"siteId": r.Root.Site})
			case "highlights":
				_ = bus.Publish("books.changed", "", map[string]string{"siteId": r.Root.Site})
			case "watched":
				_ = bus.Publish("cinema.changed", "", map[string]string{"siteId": r.Root.Site})
			case "tags":
				_ = bus.Publish("media.changed", "", map[string]string{"siteId": r.Root.Site})
			case "progress":
				_ = bus.Publish("progress.changed", "", map[string]string{"siteId": r.Root.Site})
				_ = bus.Publish("files.changed", "", map[string]string{"siteId": r.Root.Site})
			default:
				_ = bus.Publish("files.changed", "", map[string]string{"siteId": r.Root.Site})
			}
		}
	}
	pending, err := store.All[store.Delta](ctx, db, "out:"+cfg.Space)
	if err != nil {
		return err
	}
	for i, d := range pending {
		if !One(d.Scope, r.Scopes...) {
			return jobs.Conflict
		}
		name := fmt.Sprintf("drive-meta-%s-%020d.json", d.Device, d.Seq)
		p := path.Join(r.Root.Path, name)
		b, err := json.Marshal(d)
		if err != nil || len(b) > 1<<20 {
			return jobs.Conflict
		}
		if exists[name] {
			prev, err := deltaBytes(ctx, c, p)
			if err != nil || !bytes.Equal(prev, b) {
				return jobs.Conflict
			}
		} else if err = c.Put(ctx, p, bytes.NewReader(b), int64(len(b))); err != nil {
			return err
		}
		if err = db.Batch(ctx, store.Change{Bucket: "out:" + cfg.Space, ID: fmt.Sprintf("%020d", d.Seq)}); err != nil {
			return err
		}
		if err = report("push", int64(i+1), int64(len(pending)), "items", nil); err != nil {
			return err
		}
	}
	at := time.Now().UTC()
	cfg.Public.Last = &at
	if err = db.Batch(ctx, store.Change{Bucket: "replica", ID: "config", Value: cfg}); err != nil {
		return err
	}
	current, err := db.ReplicaSettings(ctx)
	if err == nil {
		_ = bus.Publish("sync.metadata.changed", "", current.Public)
	}
	return err
}
