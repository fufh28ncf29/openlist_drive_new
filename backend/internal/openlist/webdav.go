package openlist

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// Apply the policy at the final write boundary, including queued jobs.
// Moving/deleting a parent of a protected mount is also a write to that mount.
func (c Client) Blocks(p string) bool {
	if c.Locked == "" || p == "" {
		return false
	}
	p = path.Clean(p)
	for _, root := range strings.Split(c.Locked, "\n") {
		if root == "/" || p == "/" || root == p || strings.HasPrefix(p, root+"/") || strings.HasPrefix(root, p+"/") {
			return true
		}
	}
	return false
}

func (c Client) davLogin(ctx context.Context, in Login) (Client, Account, error) {
	if in.Token != "" || in.OTP != "" || in.Username == "" || in.Password == "" || strings.Contains(in.Username, ":") {
		return Client{}, Account{}, ErrAuth
	}
	c.Token = base64.StdEncoding.EncodeToString([]byte(in.Username + ":" + in.Password))
	me, err := c.davMe(ctx)
	return c, me, err
}

func (c Client) davMe(ctx context.Context) (Account, error) {
	raw, err := base64.StdEncoding.DecodeString(c.Token)
	user, _, ok := strings.Cut(string(raw), ":")
	clear(raw)
	if err != nil || !ok || user == "" {
		return Account{}, ErrAuth
	}
	root, _, err := c.davProps(ctx, "/", "0")
	if err != nil {
		return Account{}, err
	}
	if root.Resource.Collection == nil {
		return Account{}, ErrUpstream
	}
	return Account{ID: fmt.Sprintf("dav-%x", sha256.Sum256([]byte(user))), Username: user, Role: "user", BasePath: "/", Permissions: []string{}}, nil
}

func (c Client) davURL(p string) (*url.URL, error) {
	u, err := url.Parse(c.Base)
	if err != nil || !strings.HasPrefix(p, "/") || path.Clean(p) != p || strings.ContainsAny(p, "\\\x00\r\n") {
		return nil, ErrUpstream
	}
	u.Path += p
	u.RawPath = ""
	return u, nil
}

func (c Client) davRequest(ctx context.Context, method, p string, body io.Reader) (*http.Request, error) {
	u, err := c.davURL(p)
	if err != nil {
		return nil, err
	}
	if (method == "PROPFIND" || method == "MKCOL") && !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, ErrUpstream
	}
	req.Header.Set("Authorization", "Basic "+c.Token)
	return req, nil
}

func (c Client) davStream(ctx context.Context, p, span string) (*http.Response, error) {
	r, err := c.davRequest(ctx, "GET", p, nil)
	if err != nil {
		return nil, err
	}
	if span != "" {
		r.Header.Set("Range", span)
	}
	res, err := upstream.Do(r)
	if err != nil {
		return nil, ErrUpstream
	}
	return checkedStream(res, span)
}

func (c Client) davMutate(ctx context.Context, action, src, dst string) error {
	switch action {
	case "mkdir":
		return c.davWrite(ctx, "MKCOL", dst, "", nil, 0)
	case "rename", "move":
		return c.davWrite(ctx, "MOVE", src, dst, nil, 0)
	case "copy":
		return c.davWrite(ctx, "COPY", src, dst, nil, 0)
	case "remove":
		return c.davWrite(ctx, "DELETE", src, "", nil, 0)
	}
	return ErrUnsupported
}

func (c Client) davWrite(ctx context.Context, method, p, dst string, body io.Reader, size int64) error {
	if p == "/" || dst == "/" {
		return ErrAuth
	}
	r, err := c.davRequest(ctx, method, p, body)
	if err != nil {
		return err
	}
	if dst != "" {
		u, err := c.davURL(dst)
		if err != nil {
			return err
		}
		r.Header.Set("Destination", u.String())
		r.Header.Set("Overwrite", "F")
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/octet-stream")
		r.ContentLength = size
		if size == 0 {
			r.Body = http.NoBody
		}
	}
	res, err := upstream.Do(r)
	if err != nil {
		return ErrUpstream
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200, 201, 204:
		return nil
	case 401, 403:
		return ErrAuth
	case 404:
		return ErrNotFound
	}
	return ErrUpstream
}

type davProp struct {
	Resource struct {
		Collection *struct{} `xml:"DAV: collection"`
	} `xml:"DAV: resourcetype"`
	Size     string `xml:"DAV: getcontentlength"`
	Modified string `xml:"DAV: getlastmodified"`
	Free     *int64 `xml:"DAV: quota-available-bytes"`
	Used     *int64 `xml:"DAV: quota-used-bytes"`
}

type davMulti struct {
	XMLName xml.Name `xml:"DAV: multistatus"`
	Rows    []struct {
		Href  string `xml:"DAV: href"`
		Stats []struct {
			Status string  `xml:"DAV: status"`
			Prop   davProp `xml:"DAV: prop"`
		} `xml:"DAV: propstat"`
	} `xml:"DAV: response"`
}

const davQuery = `<propfind xmlns="DAV:"><prop><resourcetype/><getcontentlength/><getlastmodified/><quota-available-bytes/><quota-used-bytes/></prop></propfind>`

func (c Client) davProps(ctx context.Context, dir, depth string) (davProp, []Item, error) {
	var root davProp
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	req, err := c.davRequest(ctx, "PROPFIND", dir, strings.NewReader(davQuery))
	if err != nil {
		return root, nil, err
	}
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	req.Header.Set("Depth", depth)
	res, err := upstream.Do(req)
	if err != nil {
		return root, nil, ErrUpstream
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return root, nil, ErrAuth
	case 404:
		return root, nil, ErrNotFound
	case 207:
	default:
		return root, nil, ErrUpstream
	}
	var multi davMulti
	data, err := io.ReadAll(io.LimitReader(res.Body, (64<<20)+1))
	if err != nil || len(data) > 64<<20 || xml.Unmarshal(data, &multi) != nil || len(multi.Rows) > 200001 {
		return root, nil, ErrUpstream
	}
	parent := strings.TrimSuffix(req.URL.Path, "/")
	items := []Item{}
	seen := map[string]bool{}
	for _, row := range multi.Rows {
		ref, err := url.Parse(strings.TrimSpace(row.Href))
		if err != nil || ref.User != nil || ref.Path == "" || ref.RawQuery != "" || ref.Fragment != "" ||
			strings.ContainsAny(ref.Path, "\\\x00\r\n") || strings.Contains(strings.ToLower(ref.EscapedPath()), "%2f") {
			return root, nil, ErrUpstream
		}
		u := req.URL.ResolveReference(ref)
		p := strings.TrimSuffix(u.Path, "/")
		if !strings.EqualFold(u.Host, req.URL.Host) || u.Scheme != req.URL.Scheme || seen[p] ||
			(p != parent && (depth != "1" || !strings.HasPrefix(p, parent+"/") || strings.Contains(strings.TrimPrefix(p, parent+"/"), "/"))) {
			return root, nil, ErrUpstream
		}
		seen[p] = true
		var prop *davProp
		for i := range row.Stats {
			stat := &row.Stats[i]
			if f := strings.Fields(stat.Status); len(f) >= 2 && f[1] == "200" {
				prop = &stat.Prop
				break
			}
		}
		// Never let a failed member of a multistatus look like a deletion.
		if prop == nil {
			return root, nil, ErrUpstream
		}
		if p == parent {
			root = *prop
			continue
		}
		item := Item{Name: path.Base(p), Size: -1, Directory: prop.Resource.Collection != nil}
		if n, err := strconv.ParseInt(prop.Size, 10, 64); err == nil && n >= 0 {
			item.Size = n
		}
		if t, err := http.ParseTime(prop.Modified); err == nil {
			item.Modified = &t
		}
		items = append(items, item)
	}
	if !seen[parent] || root.Resource.Collection == nil {
		return root, nil, ErrUpstream
	}
	return root, items, nil
}

func (c Client) davList(ctx context.Context, dir string) ([]Item, error) {
	_, items, err := c.davProps(ctx, dir, "1")
	return items, err
}
