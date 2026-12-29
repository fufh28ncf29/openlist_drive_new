package index

import (
	"context"
	"crypto/hmac"
	"errors"
	"path"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

type Hit struct {
	Path string  `json:"path"`
	Name string  `json:"name"`
	Kind string  `json:"kind"`
	Size *string `json:"size"`
}

type Hits struct {
	Items []Hit   `json:"items"`
	Next  *string `json:"next"`
	Total int     `json:"total"`
}

// OpenList's pinned search handler returns physical parent paths, but accepts
// requests relative to the current user's base. Never expose the base itself.
func relativeParent(base, parent string) (string, bool) {
	if !files.Path(base) || !files.Path(parent) {
		return "", false
	}
	if base == "/" {
		return parent, true
	}
	if parent == base {
		return "/", true
	}
	if !strings.HasPrefix(parent, base+"/") {
		return "", false
	}
	return strings.TrimPrefix(parent, base), true
}

// Only resolve a result through a complete parent listing when it is opened.
// Partial search responses must never replace the catalog's directory snapshot.
func (c Catalog) Remote(ctx context.Context, client openlist.Client, site store.Site, q store.Query, cursor string) (Hits, error) {
	me, err := client.Me(ctx)
	if err != nil {
		return Hits{}, err
	}
	if me.ID != site.Account {
		return Hits{}, openlist.ErrAuth
	}
	q.Sort = "remote"
	scope := strings.Join([]string{"search", site.Rev, me.ID, me.BasePath}, "\x00")
	previous := -1
	if cursor != "" {
		total, token, ok := strings.Cut(cursor, ":")
		pos, _, _ := strings.Cut(token, ".")
		n, e1 := strconv.Atoi(pos)
		t, e2 := strconv.Atoi(total)
		if !ok || e1 != nil || e2 != nil || n < q.Limit || n%q.Limit != 0 || n >= t {
			return Hits{}, ErrCursor
		}
		q.Offset, previous = n, t
		if !hmac.Equal([]byte(token), []byte(c.cursor(q, scope+":"+total))) {
			return Hits{}, ErrCursor
		}
	}
	nodes, total, err := client.Search(ctx, q.Dir, q.Text, 1+q.Offset/q.Limit, q.Limit)
	if errors.Is(err, openlist.ErrNotFound) {
		return Hits{}, ErrSearchUnavailable
	}
	if err != nil {
		return Hits{}, err
	}
	if previous >= 0 && total != previous {
		return Hits{}, ErrCursor
	}
	if len(nodes) != min(total-q.Offset, q.Limit) {
		return Hits{}, openlist.ErrUpstream
	}
	out := Hits{Items: []Hit{}, Total: total}
	seen := map[string]bool{}
	for _, node := range nodes {
		parent, ok := relativeParent(me.BasePath, node.Parent)
		name := node.Name
		if !ok || name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
			return Hits{}, openlist.ErrUpstream
		}
		p := path.Join(parent, name)
		if !files.Path(p) || !strings.HasPrefix(p, strings.TrimSuffix(q.Dir, "/")+"/") || seen[p] {
			return Hits{}, openlist.ErrUpstream
		}
		seen[p] = true
		hit := Hit{Path: p, Name: name, Kind: files.Kind(name)}
		if node.Dir {
			hit.Kind = "folder"
		} else if node.Size >= 0 {
			size := strconv.FormatInt(node.Size, 10)
			hit.Size = &size
		}
		out.Items = append(out.Items, hit)
	}
	q.Offset += len(nodes)
	if q.Offset < total {
		count := strconv.Itoa(total)
		next := count + ":" + c.cursor(q, scope+":"+count)
		out.Next = &next
	}
	return out, nil
}

var ErrSearchUnavailable = errors.New("search unavailable")
