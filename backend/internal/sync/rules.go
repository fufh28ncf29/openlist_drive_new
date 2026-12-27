// Package syncer owns two-sided snapshots and plans. Only complete snapshots
// may authorize a deletion, and even then only a move to a private trash folder.
package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

type RuleInput struct {
	Name      string         `json:"name"`
	Local     transfer.Local `json:"local"`
	Remote    transfer.Path  `json:"remote"`
	Direction string         `json:"direction"`
	Ignore    []string       `json:"ignore"`
	Delete    string         `json:"deletePolicy"`
	Conflict  string         `json:"conflict"`
	Interval  int            `json:"intervalSec"`
	Enabled   bool           `json:"enabled"`
}
type Rule struct {
	RuleInput
	ID     string     `json:"id"`
	Rev    string     `json:"rev"`
	Last   *time.Time `json:"lastSuccessAt"`
	Anchor *string    `json:"anchor"`
}
type Binding struct {
	Rule  Rule
	Owner string
	Root  string
}
type Conflict struct {
	ID       string  `json:"id"`
	Rev      string  `json:"rev"`
	RuleID   string  `json:"ruleId"`
	Relative string  `json:"relative"`
	Local    *string `json:"localRev"`
	Remote   *string `json:"remoteRev"`
	Reason   string  `json:"reason"`
}
type Run struct {
	ID      string
	Rev     string
	Dry     bool
	Resolve *Conflict
	Choice  string
}
type stamp struct{ Hash, Stat string }
type pair struct{ L, R stamp }
type baseline map[string]pair

func One(v string, set ...string) bool { return slices.Contains(set, v) }
func (r RuleInput) Valid() bool {
	if strings.TrimSpace(r.Name) == "" || !transfer.ValidLocal(r.Local) || !transfer.ValidPath(r.Remote) || !One(r.Direction, "both", "upload", "download") || !One(r.Delete, "never", "trash") || !One(r.Conflict, "ask", "keepBoth", "local", "remote") || r.Interval < 0 || r.Interval > 31536000 {
		return false
	}
	for _, pat := range r.Ignore {
		if _, err := path.Match(pat, ""); err != nil {
			return false
		}
	}
	return true
}
func (r Rule) skip(rel string) bool {
	name := path.Base(rel)
	if name == ".drive-trash" || strings.HasPrefix(name, ".drive-") && strings.HasSuffix(name, ".part") {
		return true
	}
	for _, pat := range r.Ignore {
		if a, _ := path.Match(pat, rel); a {
			return true
		}
		if a, _ := path.Match(pat, name); a {
			return true
		}
		if strings.HasSuffix(pat, "/**") && rel == strings.TrimSuffix(pat, "/**") {
			return true
		}
	}
	return false
}
func decide(r Rule, old, now pair) string {
	l, h := now.L.Hash, now.R.Hash
	if l == h {
		return "equal"
	}
	if l == "dir" || h == "dir" {
		if l != "" && h != "" {
			return "ask"
		}
		if l != "" && r.Direction != "download" {
			return "mkdirRemote"
		}
		if h != "" && r.Direction != "upload" {
			return "mkdirLocal"
		}
		return "skip"
	}
	left, right := old.L.Hash != l, old.R.Hash != h
	if !left && !right {
		return "skip"
	}
	if left && right {
		if r.Direction == "upload" && r.Conflict != "local" || r.Direction == "download" && r.Conflict != "remote" {
			return "ask"
		}
		if r.Conflict == "keepBoth" && (l == "" || h == "") {
			return "ask"
		}
		return r.Conflict
	}
	if l == "" {
		if old.L.Hash != "" && r.Delete == "trash" && r.Direction != "download" {
			return "trashRemote"
		}
		if r.Direction == "upload" {
			return "skip"
		}
		return "remote"
	}
	if h == "" {
		if old.R.Hash != "" && r.Delete == "trash" && r.Direction != "upload" {
			return "trashLocal"
		}
		if r.Direction == "download" {
			return "skip"
		}
		return "local"
	}
	if r.Direction == "upload" || r.Direction == "both" && left {
		return "local"
	}
	return "remote"
}

type Runner struct {
	DB     *store.Store
	Bus    *events.Bus
	Env    transfer.Env
	Rule   Rule
	Client openlist.Client
	Root   *os.Root
}

func (x *Runner) target(rel string, local bool) transfer.Target {
	if local {
		return transfer.Target{Local: &transfer.Local{Root: x.Rule.Local.Root, Relative: path.Join(x.Rule.Local.Relative, rel)}}
	}
	return transfer.Target{Remote: &transfer.Path{Site: x.Rule.Remote.Site, Path: path.Join(x.Rule.Remote.Path, rel)}}
}
func (x *Runner) digest(ctx context.Context, rel string, local bool, size int64) (string, error) {
	src, _, err := x.Env.Read(ctx, x.target(rel, local))
	if err != nil {
		return "", err
	}
	defer src.Close()
	h := sha256.New()
	n, err := io.Copy(h, src)
	if err != nil || size >= 0 && n != size {
		return "", io.ErrUnexpectedEOF
	}
	return hex.EncodeToString(h.Sum(nil)), ctx.Err()
}

func (x *Runner) snapshot(ctx context.Context, old baseline) (baseline, error) {
	now := baseline{}
	base := x.Rule.Local.Relative
	err := fs.WalkDir(x.Root.FS(), base, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if name == base {
			if !d.IsDir() {
				return os.ErrInvalid
			}
			return nil
		}
		rel := strings.TrimPrefix(name, strings.TrimSuffix(base, "/")+"/")
		if !files.Path("/"+rel) || !transfer.ValidLocal(transfer.Local{Root: "r", Relative: rel}) {
			return os.ErrInvalid
		}
		if x.Rule.skip(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return os.ErrPermission
		}
		meta, err := d.Info()
		if err != nil {
			return err
		}
		p := now[rel]
		p.L = stamp{Hash: "dir"}
		if !d.IsDir() {
			if !meta.Mode().IsRegular() {
				return os.ErrInvalid
			}
			key := fmt.Sprintf("%d:%d", meta.Size(), meta.ModTime().UnixNano())
			p.L = old[rel].L
			if p.L.Stat != key {
				sum, err := x.digest(ctx, rel, true, meta.Size())
				if err != nil {
					return err
				}
				p.L = stamp{sum, key}
			}
		}
		now[rel] = p
		return nil
	})
	if err != nil {
		return nil, err
	}
	queue := []string{""}
	for i := 0; i < len(queue); i++ {
		if len(queue) > 100000 {
			return nil, os.ErrInvalid
		}
		list, err := x.Client.List(ctx, path.Join(x.Rule.Remote.Path, queue[i]), true)
		if err != nil {
			return nil, err
		}
		for _, f := range list {
			if f.Name == "" || strings.Contains(f.Name, "/") || !files.Path("/"+f.Name) {
				return nil, os.ErrInvalid
			}
			rel := path.Join(queue[i], f.Name)
			if !transfer.ValidLocal(transfer.Local{Root: "r", Relative: rel}) {
				return nil, os.ErrInvalid
			}
			if x.Rule.skip(rel) {
				continue
			}
			p := now[rel]
			if p.R.Hash != "" {
				return nil, openlist.ErrUpstream
			}
			if f.Directory {
				p.R = stamp{Hash: "dir"}
				queue = append(queue, rel)
			} else {
				key := ""
				if f.Modified != nil {
					key = fmt.Sprintf("%d:%d", f.Size, f.Modified.UnixNano())
				}
				p.R = old[rel].R
				if key == "" || p.R.Stat != key {
					sum, err := x.digest(ctx, rel, false, f.Size)
					if err != nil {
						return nil, err
					}
					p.R = stamp{sum, key}
				}
			}
			now[rel] = p
		}
	}
	return now, nil
}
func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
func conflictKey(rule, rel string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(rule+"\x00"+rel)))
}

func (x *Runner) verify(ctx context.Context, rel string, p pair) error {
	for _, local := range []bool{true, false} {
		expected := p.R.Hash
		if local {
			expected = p.L.Hash
		}
		if expected == "dir" {
			continue
		}
		if expected == "" {
			if local {
				_, err := x.Root.Lstat(x.target(rel, true).Local.Relative)
				if !errors.Is(err, os.ErrNotExist) {
					return jobs.Conflict
				}
			} else {
				_, exists, err := x.Client.Find(ctx, x.target(rel, false).Remote.Path)
				if err != nil || exists {
					return jobs.Conflict
				}
			}
			continue
		}
		sum, err := x.digest(ctx, rel, local, -1)
		if err != nil || sum != expected {
			return jobs.Conflict
		}
	}
	return nil
}

func (x *Runner) apply(ctx context.Context, rel, action string, p pair) error {
	l, r := x.target(rel, true), x.target(rel, false)
	if !x.Env.Roots[x.Rule.Local.Root].Writable && One(action, "remote", "trashLocal", "mkdirLocal", "keepBoth") {
		return os.ErrPermission
	}
	switch action {
	case "mkdirLocal":
		return x.Root.MkdirAll(l.Local.Relative, 0700)
	case "mkdirRemote":
		return x.Client.Mutate(ctx, "mkdir", "", r.Remote.Path)
	case "skip", "equal":
		return nil
	}
	if err := x.verify(ctx, rel, p); err != nil {
		return err
	}
	if action == "local" && p.L.Hash == "" {
		action = "trashRemote"
	}
	if action == "remote" && p.R.Hash == "" {
		action = "trashLocal"
	}
	copyFile := func(src, dst transfer.Target, checksum, policy string) error {
		return x.Env.Copy(ctx, transfer.Request{Source: src, Destination: dst, Engine: "go", Collision: policy, Checksum: checksum}, nil)
	}
	switch action {
	case "keepBoth":
		if p.L.Hash == "" || p.R.Hash == "" {
			return jobs.Conflict
		}
		extra := rel + ".conflict-" + events.ID()[:12]
		if err := copyFile(l, x.target(extra, false), p.L.Hash, "fail"); err != nil {
			return err
		}
		if err := x.Root.Link(l.Local.Relative, x.target(extra, true).Local.Relative); err != nil {
			return err
		}
		return copyFile(r, l, p.R.Hash, "replace")
	case "local":
		policy := "replace"
		if p.R.Hash == "" {
			policy = "fail"
		}
		return copyFile(l, r, p.L.Hash, policy)
	case "remote":
		policy := "replace"
		if p.L.Hash == "" {
			policy = "fail"
		}
		return copyFile(r, l, p.R.Hash, policy)
	case "trashLocal", "trashRemote":
		if x.Rule.Delete != "trash" {
			return os.ErrPermission
		}
		sub := path.Join(".drive-trash", events.ID())
		if action == "trashLocal" {
			dir := path.Join(x.Rule.Local.Relative, sub)
			if err := x.Root.MkdirAll(dir, 0700); err != nil {
				return err
			}
			return x.Root.Rename(l.Local.Relative, path.Join(dir, path.Base(rel)))
		}
		dir := path.Join(x.Rule.Remote.Path, sub)
		if err := x.Client.Mutate(ctx, "mkdir", "", dir); err != nil {
			return err
		}
		return x.Client.Mutate(ctx, "move", r.Remote.Path, path.Join(dir, path.Base(rel)))
	}
	return os.ErrInvalid
}
