package openlist

import (
	"context"
	"strconv"
)

// Decode only the fields needed for discovery. Upstream URL and signing
// metadata must not be copied to a search result or a quota response.
type SearchNode struct {
	Parent string `json:"parent"`
	Name   string `json:"name"`
	Dir    bool   `json:"is_dir"`
	Size   int64  `json:"size"`
}

func (c Client) Search(ctx context.Context, parent, keywords string, page, limit int) ([]SearchNode, int, error) {
	var result struct {
		Content []SearchNode
		Total   *int
	}
	err := c.call(ctx, "/api/fs/search", map[string]any{
		"parent": parent, "keywords": keywords, "scope": 0, "page": page, "per_page": limit,
	}, &result)
	if err != nil {
		return nil, 0, err
	}
	if result.Total == nil || *result.Total < 0 || len(result.Content) > limit {
		return nil, 0, ErrUpstream
	}
	return result.Content, *result.Total, nil
}

type Capacity struct {
	Total string `json:"totalBytes"`
	Used  string `json:"usedBytes"`
	Free  string `json:"freeBytes"`
}

func (c Client) Capacity(ctx context.Context, dir string) (*Capacity, error) {
	if c.DAV {
		v, _, err := c.davProps(ctx, dir, "0")
		if err != nil || v.Free == nil || v.Used == nil || *v.Free < 0 || *v.Used < 0 || *v.Free+*v.Used <= 0 {
			return nil, err
		}
		return &Capacity{strconv.FormatInt(*v.Free+*v.Used, 10), strconv.FormatInt(*v.Used, 10), strconv.FormatInt(*v.Free, 10)}, nil
	}
	var result struct {
		Directory bool `json:"is_dir"`
		Details   *struct {
			Total *int64 `json:"total_space"`
			Used  *int64 `json:"used_space"`
			Free  *int64 `json:"free_space"`
		} `json:"mount_details"`
	}
	if err := c.call(ctx, "/api/fs/get", map[string]string{"path": dir}, &result); err != nil {
		return nil, err
	}
	d := result.Details
	if !result.Directory || d == nil || d.Total == nil || d.Used == nil || *d.Total <= 0 || *d.Used < 0 || *d.Used > *d.Total {
		return nil, nil
	}
	free := *d.Total - *d.Used
	if d.Free != nil && *d.Free != free {
		return nil, nil
	}
	return &Capacity{strconv.FormatInt(*d.Total, 10), strconv.FormatInt(*d.Used, 10), strconv.FormatInt(free, 10)}, nil
}
