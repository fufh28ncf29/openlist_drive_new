// Package openlist isolates the upstream API and its authentication headers.
package openlist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	ErrAuth        = errors.New("invalid session")
	ErrUpstream    = errors.New("invalid upstream response")
	ErrNotFound    = errors.New("remote object missing")
	ErrUnsupported = errors.New("operation unavailable")
	ErrRange       = errors.New("unsupported range")
)

type Client struct {
	Base, Token string
	DAV         bool
	Locked      string
}

var transport = &http.Transport{
	DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 120 * time.Second,
	IdleConnTimeout: 60 * time.Second, MaxIdleConnsPerHost: 16, DisableCompression: true,
}

// Redirects are not part of our upstream JSON or forced-proxy contract.
var upstream = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func Base(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		strings.ContainsAny(raw, "#\\") || u.RawPath != "" || strings.Contains(u.Path, "..") ||
		(u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) {
		return "", errors.New("expected HTTPS or loopback")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

type Account struct {
	ID          string   `json:"id"`
	Username    string   `json:"username"`
	Role        string   `json:"role"`
	Admin       bool     `json:"admin"`
	BasePath    string   `json:"basePath"`
	Permissions []string `json:"permissions"`
}
type Login struct {
	Username string `json:"username"`
	Password string `json:"password"`
	OTP      string `json:"otp"`
	Token    string `json:"token"`
}
type Item struct {
	Name      string     `json:"name"`
	Size      int64      `json:"size"`
	Directory bool       `json:"is_dir"`
	Modified  *time.Time `json:"modified"`
	Sign      string     `json:"sign"`
	Thumb     string     `json:"thumb"`
}

func (c Client) call(ctx context.Context, path string, body, target any) error {
	return c.callWith(ctx, path, body, target, 30*time.Second, 8<<20)
}

func (c Client) callWith(ctx context.Context, path string, body, target any, timeout time.Duration, maxBytes int64) error {
	if c.DAV {
		return ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := http.MethodGet
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		method = http.MethodPost
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, reader)
	if err != nil {
		return ErrUpstream
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", c.Token)
	}
	res, err := upstream.Do(req)
	if err != nil {
		return ErrUpstream
	}
	defer res.Body.Close()
	var out struct {
		Code int
		Data json.RawMessage
	}
	if res.StatusCode == 200 {
		data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
		if err != nil || int64(len(data)) > maxBytes || json.Unmarshal(data, &out) != nil {
			return ErrUpstream
		}
	} else {
		out.Code = res.StatusCode
	}
	switch out.Code {
	case 401, 403:
		return ErrAuth
	case 404:
		return ErrNotFound
	case 200:
		if target == nil {
			return nil
		}
		if string(out.Data) != "null" && json.Unmarshal(out.Data, target) == nil {
			return nil
		}
	}
	return ErrUpstream
}

func roleName(role int) string {
	switch role {
	case 2:
		return "admin"
	case 1:
		return "guest"
	default:
		return "general"
	}
}

func (c Client) Me(ctx context.Context) (Account, error) {
	if c.DAV {
		return c.davMe(ctx)
	}
	var v struct {
		ID         json.Number
		Username   string
		Role       int
		BasePath   string `json:"base_path"`
		Permission int
	}
	if err := c.call(ctx, "/api/me", nil, &v); err != nil {
		return Account{}, err
	}
	if v.ID == "" || v.Username == "" {
		return Account{}, ErrUpstream
	}
	base := v.BasePath
	if base == "" {
		base = "/"
	}
	return Account{
		ID:          v.ID.String(),
		Username:    v.Username,
		Role:        roleName(v.Role),
		Admin:       v.Role == 2,
		BasePath:    base,
		Permissions: []string{fmt.Sprintf("openlist:%d", v.Permission)},
	}, nil
}

func (c Client) Authenticate(ctx context.Context, in Login) (Client, Account, error) {
	if c.DAV {
		return c.davLogin(ctx, in)
	}
	c.Token = in.Token
	if c.Token == "" {
		var out struct{ Token string }
		payload := map[string]string{"username": in.Username, "password": in.Password}
		if in.OTP != "" {
			payload["otp_code"] = in.OTP
		}
		if err := c.call(ctx, "/api/auth/login", payload, &out); err != nil {
			return Client{}, Account{}, err
		}
		if out.Token == "" {
			return Client{}, Account{}, ErrAuth
		}
		c.Token = out.Token
	}
	account, err := c.Me(ctx)
	return c, account, err
}

// List does not release an incomplete listing if a later page fails.
func (c Client) List(ctx context.Context, dir string, refresh bool) ([]Item, error) {
	return c.ListPages(ctx, dir, refresh, nil)
}

// ListPages fetches directory pages (up to 1000 items/page, 120s timeout, 64 MiB limit)
// and optionally invokes onPage after each page arrives so interactive browsers can
// display large folders progressively while strict completeness checks still apply.
func (c Client) ListPages(ctx context.Context, dir string, refresh bool, onPage func(page int, items []Item, total int) error) ([]Item, error) {
	if c.DAV {
		items, err := c.davList(ctx, dir)
		if err == nil && onPage != nil {
			if err = onPage(1, items, len(items)); err != nil {
				return nil, err
			}
		}
		return items, err
	}
	var all []Item
	seen := map[string]bool{}
	total := -1
	for page := 1; ; page++ {
		var part struct {
			Content []Item
			Total   *int
		}
		err := c.callWith(ctx, "/api/fs/list", map[string]any{"path": dir, "page": page, "per_page": 1000, "refresh": refresh && page == 1}, &part, 120*time.Second, 64<<20)
		if err != nil {
			return nil, err
		}
		if part.Total == nil || *part.Total < 0 || *part.Total > 250000 || (total != -1 && total != *part.Total) {
			return nil, ErrUpstream
		}
		total = *part.Total
		// An overlapping page can hide a missing sibling even when the total matches.
		for _, item := range part.Content {
			if item.Name == "" || seen[item.Name] {
				return nil, ErrUpstream
			}
			seen[item.Name] = true
		}
		all = append(all, part.Content...)
		if onPage != nil && len(part.Content) > 0 {
			if err := onPage(page, part.Content, total); err != nil {
				return nil, err
			}
		}
		if len(all) == total {
			return all, nil
		}
		if len(part.Content) == 0 || len(all) > total || page >= 2000 {
			return nil, ErrUpstream
		}
	}
}

// Force OpenList's same-origin proxy. Never fetch an arbitrary raw_url or
// forward credentials to a redirect target.
func (c Client) Stream(ctx context.Context, path, span string) (*http.Response, error) {
	return c.stream(ctx, path, span, false)
}

// Preview prefers a provider thumbnail on this exact origin. Never expose
// signed paths to the WebView or send a token to a supplied URL.
func (c Client) Preview(ctx context.Context, path string, lite bool) (*http.Response, error) {
	span := ""
	if lite {
		span = "bytes=0-131071"
	}
	return c.stream(ctx, path, span, true)
}

func (c Client) stream(ctx context.Context, path, span string, preview bool) (*http.Response, error) {
	if c.DAV {
		return c.davStream(ctx, path, span)
	}
	var info Item
	if err := c.call(ctx, "/api/fs/get", map[string]string{"path": path}, &info); err != nil {
		return nil, err
	}
	if info.Directory {
		return nil, ErrNotFound
	}
	target, err := url.Parse(c.Base)
	if err != nil {
		return nil, ErrUpstream
	}
	if preview && info.Thumb != "" {
		u, err := target.Parse(info.Thumb)
		if err == nil && u.Scheme == target.Scheme && u.Host == target.Host && u.User == nil && !strings.Contains(u.Path, "..") {
			req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
			if err == nil {
				if res, err := upstream.Do(req); err == nil {
					if res.StatusCode == http.StatusOK && res.ContentLength <= 2<<20 && strings.HasPrefix(res.Header.Get("Content-Type"), "image/") {
						return res, nil
					}
					res.Body.Close()
				}
			}
		}
	}
	target.Path += "/p" + path
	q := url.Values{"force": {"1"}, "d": {"1"}}
	if info.Sign != "" {
		q.Set("sign", info.Sign)
	}
	target.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", target.String(), nil)
	if err != nil {
		return nil, ErrUpstream
	}
	req.Header.Set("Authorization", c.Token)
	if span != "" {
		req.Header.Set("Range", span)
	}
	res, err := upstream.Do(req)
	if err != nil {
		return nil, ErrUpstream
	}
	return checkedStream(res, span)
}

func checkedStream(res *http.Response, span string) (*http.Response, error) {
	var err error
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403:
		err = ErrAuth
	case res.StatusCode == 404:
		err = ErrNotFound
	case res.StatusCode == 416 || (span != "" && res.StatusCode == 200):
		err = ErrRange
	case span != "" && res.StatusCode == 206 && matchesRange(span, res.Header.Get("Content-Range"), res.ContentLength):
		return res, nil
	case span == "" && res.StatusCode == 200:
		return res, nil
	default:
		err = ErrUpstream
	}
	res.Body.Close()
	return nil, err
}

// Reject a 206 for the wrong segment before it can corrupt a seek or download.
func matchesRange(span, actual string, length int64) bool {
	if !strings.HasPrefix(span, "bytes=") || !strings.HasPrefix(actual, "bytes ") {
		return false
	}
	wantStart, wantEnd, ok := strings.Cut(span[6:], "-")
	if !ok {
		return false
	}
	segment, total, ok := strings.Cut(actual[6:], "/")
	if !ok {
		return false
	}
	start, end, ok := strings.Cut(segment, "-")
	first, e1 := strconv.ParseInt(start, 10, 64)
	last, e2 := strconv.ParseInt(end, 10, 64)
	size, e3 := strconv.ParseInt(total, 10, 64)
	if !ok || e1 != nil || e2 != nil || e3 != nil || first < 0 || last < first || last >= size {
		return false
	}
	if length >= 0 && length != last-first+1 {
		return false
	}
	if wantStart == "" {
		n, err := strconv.ParseInt(wantEnd, 10, 64)
		return err == nil && n > 0 && first == max(0, size-n) && last == size-1
	}
	offset, err := strconv.ParseInt(wantStart, 10, 64)
	if err != nil || offset != first {
		return false
	}
	if wantEnd == "" {
		return last == size-1
	}
	limit, err := strconv.ParseInt(wantEnd, 10, 64)
	return err == nil && last == min(limit, size-1)
}
