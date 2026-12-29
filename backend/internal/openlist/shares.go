package openlist

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

type Share struct {
	ID       string     `json:"id"`
	Link     string     `json:"link"`
	Expires  *time.Time `json:"expires"`
	Disabled bool       `json:"disabled"`
	Count    int        `json:"count"`
}

type shareInfo struct {
	ID       string
	Creator  string
	Files    []string
	Expires  *time.Time
	Disabled bool
}

var shareID = regexp.MustCompile(`^[\w\p{Han}-]{1,64}$`)

func (c Client) publicShare(v shareInfo, me Account) (Share, bool) {
	if v.Creator != me.Username || !shareID.MatchString(v.ID) {
		return Share{}, false
	}
	return Share{v.ID, c.Base + "/@s/" + url.PathEscape(v.ID), v.Expires, v.Disabled, len(v.Files)}, true
}

// Administrators may receive other owners' links, passwords and physical paths.
// Return only the current user's links and non-secret metadata.
func (c Client) Shares(ctx context.Context, me Account, page int) ([]Share, bool, error) {
	var result struct {
		Content []shareInfo
		Total   *int
	}
	err := c.call(ctx, "/api/share/list", map[string]int{"page": page, "per_page": 50}, &result)
	if err != nil {
		return nil, false, err
	}
	if result.Total == nil || *result.Total < 0 || len(result.Content) > 50 {
		return nil, false, ErrUpstream
	}
	out := []Share{}
	for _, v := range result.Content {
		if item, ok := c.publicShare(v, me); ok {
			out = append(out, item)
		}
	}
	return out, page*50 < *result.Total, nil
}

func (c Client) ShareFile(ctx context.Context, me Account, file, password string, days int) (Share, error) {
	if c.DAV || c.Blocks(file) || file == "/" || !strings.HasPrefix(file, "/") || path.Clean(file) != file ||
		!strings.HasPrefix(me.BasePath, "/") || path.Clean(me.BasePath) != me.BasePath || days < 1 || days > 30 {
		return Share{}, ErrAuth
	}
	physical := path.Join(me.BasePath, file)
	var v shareInfo
	err := c.call(ctx, "/api/share/create", map[string]any{
		"files": []string{physical}, "pwd": password, "expires": time.Now().UTC().AddDate(0, 0, days),
	}, &v)
	if err != nil {
		return Share{}, err
	}
	item, ok := c.publicShare(v, me)
	if !ok {
		return Share{}, ErrUpstream
	}
	return item, nil
}

func (c Client) RevokeShare(ctx context.Context, me Account, id string) error {
	if !shareID.MatchString(id) {
		return ErrNotFound
	}
	var v shareInfo
	if err := c.call(ctx, "/api/share/get?id="+url.QueryEscape(id), nil, &v); err != nil {
		return err
	}
	if v.Creator != me.Username || v.ID != id {
		return ErrAuth
	}
	return c.call(ctx, "/api/share/delete?id="+url.QueryEscape(id), struct{}{}, nil)
}
