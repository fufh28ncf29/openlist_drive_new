package openlist

import (
	"context"
	"net/url"
	"slices"
)

type OfflineTask struct {
	ID       string
	State    int
	Progress float64
	Total    int64 `json:"total_bytes"`
}

const offline = "/api/task/offline_download/"

func (c Client) OfflineTools(ctx context.Context) ([]string, error) {
	var tools []string
	err := c.call(ctx, "/api/public/offline_download_tools", nil, &tools)
	if err != nil {
		return nil, err
	}
	return tools, nil
}

func (c Client) AddOffline(ctx context.Context, urls []string, path, policy string) ([]OfflineTask, error) {
	tool := "aria2"
	if tools, err := c.OfflineTools(ctx); err == nil && len(tools) > 0 && !slices.Contains(tools, tool) {
		tool = tools[0]
	}
	return c.AddOfflineWithTool(ctx, urls, path, policy, tool)
}

func (c Client) AddOfflineWithTool(ctx context.Context, urls []string, path, policy, tool string) ([]OfflineTask, error) {
	if c.Blocks(path) {
		return nil, ErrAuth
	}
	if tool == "" {
		tool = "aria2"
	}
	var out struct{ Tasks []OfflineTask }
	err := c.call(ctx, "/api/fs/add_offline_download", map[string]any{"urls": urls, "path": path, "tool": tool, "delete_policy": policy}, &out)
	if err == nil && len(out.Tasks) == 0 {
		err = ErrUpstream
	}
	return out.Tasks, err
}

func (c Client) Offline(ctx context.Context, id string) (OfflineTask, error) {
	var t OfflineTask
	err := c.call(ctx, offline+"info?tid="+url.QueryEscape(id), struct{}{}, &t)
	if err == nil && t.ID != id {
		err = ErrUpstream
	}
	return t, err
}

func (c Client) RemoveOffline(ctx context.Context, id string) error {
	return c.call(ctx, offline+"delete?tid="+url.QueryEscape(id), struct{}{}, nil)
}
