package openlist

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
)

func (c Client) Mutate(ctx context.Context, action, src, dst string) error {
	if c.Blocks(dst) || action != "copy" && c.Blocks(src) {
		return ErrAuth
	}
	if c.DAV {
		return c.davMutate(ctx, action, src, dst)
	}
	var body map[string]any
	switch action {
	case "mkdir":
		body = map[string]any{"path": dst}
	case "rename":
		body = map[string]any{"path": src, "name": path.Base(dst)}
	case "move", "copy":
		body = map[string]any{"src_dir": path.Dir(src), "dst_dir": path.Dir(dst), "names": []string{path.Base(src)}}
	case "remove":
		body = map[string]any{"dir": path.Dir(src), "names": []string{path.Base(src)}}
	default:
		return ErrUpstream
	}
	return c.call(ctx, "/api/fs/"+action, body, nil)
}

func (c Client) Put(ctx context.Context, dst string, src io.Reader, size int64) error {
	if c.Blocks(dst) {
		return ErrAuth
	}
	if c.DAV {
		return c.davWrite(ctx, "PUT", dst, "", src, size)
	}
	r, err := http.NewRequestWithContext(ctx, "PUT", c.Base+"/api/fs/put", src)
	if err != nil {
		return ErrUpstream
	}
	r.Header.Set("Authorization", c.Token)
	r.Header.Set("File-Path", strings.ReplaceAll(url.PathEscape(dst), "%2F", "/"))
	r.Header.Set("Content-Type", "application/octet-stream")
	r.ContentLength = size
	if size == 0 {
		r.Body = http.NoBody
	}
	res, err := upstream.Do(r)
	if err != nil {
		return ErrUpstream
	}
	defer res.Body.Close()
	var v struct{ Code int }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&v) != nil || v.Code != 200 {
		return ErrUpstream
	}
	return nil
}

func (c Client) Find(ctx context.Context, p string) (Item, bool, error) {
	list, err := c.List(ctx, path.Dir(p), true)
	if err != nil {
		return Item{}, false, err
	}
	for _, v := range list {
		if v.Name == path.Base(p) {
			return v, true, nil
		}
	}
	return Item{}, false, nil
}
