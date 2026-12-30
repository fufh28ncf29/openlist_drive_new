package nas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
)

// DockerLogEntry represents a normalized Container Manager stdout or event log line.
type DockerLogEntry struct {
	Time      string `json:"time,omitempty"`
	Level     string `json:"level"`
	Container string `json:"container"`
	Message   string `json:"message"`
}

// DockerImage describes a Synology Container Manager local Docker image.
type DockerImage struct {
	ID         string   `json:"id"`
	Repository string   `json:"repository"`
	Tags       []string `json:"tags"`
	Size       int64    `json:"size"`
	Upgradable bool     `json:"upgradable"`
}

// DockerNetwork describes a Synology Container Manager Docker network.
type DockerNetwork struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Driver  string `json:"driver"`
	Subnet  string `json:"subnet,omitempty"`
	Gateway string `json:"gateway,omitempty"`
}

// DockerProject describes a Synology Container Manager Compose project.
type DockerProject struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// FileStationItem represents a DSM File Station share or file/directory entry.
type FileStationItem struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	IsDir     bool   `json:"isDir"`
	Size      int64  `json:"size"`
	RealPath  string `json:"realPath,omitempty"`
	Owner     string `json:"owner,omitempty"`
	Modified  int64  `json:"modifiedUnix,omitempty"`
	MountType string `json:"mountType,omitempty"`
}

// FileStationPage is a paginated File Station directory or share listing.
type FileStationPage struct {
	Path   string            `json:"path"`
	Offset int               `json:"offset"`
	Total  int               `json:"total"`
	Items  []FileStationItem `json:"items"`
}

// PhotosCapabilities reports Synology Photos personal and shared space availability.
type PhotosCapabilities struct {
	PersonalAvailable      bool   `json:"personalAvailable"`
	SharedAvailable        bool   `json:"sharedAvailable"`
	SharedDisabledByServer bool   `json:"sharedDisabledByServer"`
	UserDisplayName        string `json:"userDisplayName,omitempty"`
}

// PhotoItem represents a Synology Photos media entry from Personal or Shared Space.
type PhotoItem struct {
	ID         int    `json:"id"`
	Filename   string `json:"filename"`
	Type       string `json:"type"` // "photo" | "video" | "live"
	FileSize   int64  `json:"fileSize"`
	TakenUnix  int64  `json:"takenUnix"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	UnitID     int    `json:"unitId"`
	CacheKey   string `json:"cacheKey,omitempty"`
	Space      string `json:"space"`  // "personal" | "shared"
	Source     string `json:"source"` // always "synology_photos"
	FolderID   int    `json:"folderId,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// PhotoAlbum represents a Synology Photos album.
type PhotoAlbum struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	ItemCount     int    `json:"itemCount"`
	Type          string `json:"type"`
	Shared        bool   `json:"shared"`
	CoverUnitID   int    `json:"coverUnitId,omitempty"`
	CoverCacheKey string `json:"coverCacheKey,omitempty"`
}

// PhotoFacet represents a Synology Photos person, place (geocoding), or theme (concept).
type PhotoFacet struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	ItemCount     int    `json:"itemCount"`
	Space         string `json:"space"`
	CoverUnitID   int    `json:"coverUnitId,omitempty"`
	CoverCacheKey string `json:"coverCacheKey,omitempty"`
}

// PhotoQuery filters Synology Photos timeline/category listings.
type PhotoQuery struct {
	Space    string // "personal" | "shared"
	Offset   int
	Limit    int
	AlbumID  int
	PersonID int
	PlaceID  int
	ThemeID  int
	FolderID int
	Keyword  string
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func readMapStr(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	}
	return ""
}

// ParseDockerLogs parses both SYNO.Docker.Container.Log (stdout/stderr) and SYNO.Docker.Log (events).
func ParseDockerLogs(raw json.RawMessage, fallbackContainer string) []DockerLogEntry {
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return nil
	}
	var arr []any
	for _, key := range []string{"logs", "events", "data", "list", "items"} {
		if slice, ok := root[key].([]any); ok {
			arr = slice
			break
		}
	}
	out := []DockerLogEntry{}
	if arr == nil {
		blob := firstNonEmpty(readMapStr(root, "logs"), readMapStr(root, "log"), readMapStr(root, "content"))
		if blob != "" {
			name := firstNonEmpty(fallbackContainer, "container")
			for _, line := range strings.Split(blob, "\n") {
				line = strings.TrimRight(line, "\r")
				if strings.TrimSpace(line) != "" {
					out = append(out, DockerLogEntry{Level: "INFO", Container: name, Message: line})
				}
			}
		}
		return out
	}
	for _, item := range arr {
		if s, ok := item.(string); ok {
			if strings.TrimSpace(s) != "" {
				out = append(out, DockerLogEntry{Level: "INFO", Container: firstNonEmpty(fallbackContainer, "container"), Message: s})
			}
			continue
		}
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		msg := firstNonEmpty(
			readMapStr(obj, "event"),
			readMapStr(obj, "text"),
			readMapStr(obj, "log"),
			readMapStr(obj, "message"),
			readMapStr(obj, "description"),
			readMapStr(obj, "msg"),
			readMapStr(obj, "content"),
			readMapStr(obj, "detail"),
		)
		if msg == "" {
			continue
		}
		out = append(out, DockerLogEntry{
			Time: firstNonEmpty(
				readMapStr(obj, "time"),
				readMapStr(obj, "created"),
				readMapStr(obj, "timestamp"),
				readMapStr(obj, "date"),
				readMapStr(obj, "event_time"),
				readMapStr(obj, "create_time"),
				readMapStr(obj, "created_at"),
			),
			Level: firstNonEmpty(
				readMapStr(obj, "level"),
				readMapStr(obj, "loglevel"),
				readMapStr(obj, "severity"),
				readMapStr(obj, "stream"),
				readMapStr(obj, "type"),
				"INFO",
			),
			Container: firstNonEmpty(
				readMapStr(obj, "container"),
				readMapStr(obj, "name"),
				readMapStr(obj, "user"),
				readMapStr(obj, "username"),
				fallbackContainer,
				"Docker",
			),
			Message: msg,
		})
	}
	return out
}

// ContainerLogs fetches real container stdout/stderr via SYNO.Docker.Container.Log when a container
// name is provided, falling back to SYNO.Docker.Log (with all 9 required DSM parameters).
func (a *Session) ContainerLogs(ctx context.Context, containerFilter string, limit int) ([]DockerLogEntry, error) {
	if limit < 10 || limit > 500 {
		limit = 100
	}
	filter := strings.TrimSpace(containerFilter)
	if filter != "" && a.hasCap("SYNO.Docker.Container.Log") {
		const api = "SYNO.Docker.Container.Log"
		var raw json.RawMessage
		err := a.dsmCall(ctx, api, "list", 1, url.Values{
			"name":     {a.encodeParam(api, filter)},
			"offset":   {"0"},
			"limit":    {strconv.Itoa(limit)},
			"sort_dir": {a.encodeParam(api, "DESC")},
		}, &raw)
		if err == nil {
			if entries := ParseDockerLogs(raw, filter); len(entries) > 0 {
				return entries, nil
			}
		}
		// DSM 7.2 date_list -> get fallback
		var dateResp struct {
			Date  []string `json:"date"`
			Dates []string `json:"dates"`
			List  []string `json:"list"`
		}
		if a.dsmCall(ctx, api, "get_date_list", 1, url.Values{"name": {a.encodeParam(api, filter)}}, &dateResp) == nil {
			dates := append(append([]string(nil), dateResp.Date...), dateResp.Dates...)
			dates = append(dates, dateResp.List...)
			sort.Strings(dates)
			if len(dates) > 0 {
				latest := dates[len(dates)-1]
				if a.dsmCall(ctx, api, "get", 1, url.Values{
					"name":   {a.encodeParam(api, filter)},
					"date":   {a.encodeParam(api, latest)},
					"offset": {"0"},
					"limit":  {strconv.Itoa(limit)},
				}, &raw) == nil {
					if entries := ParseDockerLogs(raw, filter); len(entries) > 0 {
						return entries, nil
					}
				}
			}
		}
	}

	const logAPI = "SYNO.Docker.Log"
	var raw json.RawMessage
	err := a.dsmCall(ctx, logAPI, "list", 1, url.Values{
		"action":         {a.encodeParam(logAPI, "load")},
		"offset":         {"0"},
		"limit":          {strconv.Itoa(limit)},
		"sort_by":        {a.encodeParam(logAPI, "time")},
		"sort_dir":       {a.encodeParam(logAPI, "DESC")},
		"loglevel":       {a.encodeParam(logAPI, "")},
		"filter_content": {a.encodeParam(logAPI, "")},
		"datefrom":       {"0"},
		"dateto":         {"0"},
	}, &raw)
	if err != nil {
		return nil, err
	}
	entries := ParseDockerLogs(raw, filter)
	if filter != "" {
		low := strings.ToLower(filter)
		matched := make([]DockerLogEntry, 0, len(entries))
		for _, e := range entries {
			if strings.Contains(strings.ToLower(e.Container), low) || strings.Contains(strings.ToLower(e.Message), low) {
				matched = append(matched, e)
			}
		}
		if len(matched) > 0 {
			return matched, nil
		}
	}
	return entries, nil
}

// DockerImages lists Container Manager local images (SYNO.Docker.Image).
func (a *Session) DockerImages(ctx context.Context) ([]DockerImage, error) {
	var data struct {
		Images []struct {
			ID          string   `json:"id"`
			Repository  string   `json:"repository"`
			Tags        []string `json:"tags"`
			Size        int64    `json:"size"`
			VirtualSize int64    `json:"virtual_size"`
			Upgradable  bool     `json:"upgradable"`
		} `json:"images"`
	}
	if err := a.dsmCall(ctx, "SYNO.Docker.Image", "list", 1, url.Values{
		"offset":   {"0"},
		"limit":    {"-1"},
		"show_dsm": {"false"},
	}, &data); err != nil {
		return nil, err
	}
	out := make([]DockerImage, 0, len(data.Images))
	for _, it := range data.Images {
		sz := it.Size
		if sz == 0 {
			sz = it.VirtualSize
		}
		tags := it.Tags
		if tags == nil {
			tags = []string{}
		}
		out = append(out, DockerImage{
			ID:         it.ID,
			Repository: it.Repository,
			Tags:       tags,
			Size:       sz,
			Upgradable: it.Upgradable,
		})
	}
	return out, nil
}

// DockerNetworks lists Container Manager networks (SYNO.Docker.Network returns singular key "network").
func (a *Session) DockerNetworks(ctx context.Context) ([]DockerNetwork, error) {
	var data struct {
		Network  []DockerNetwork `json:"network"`
		Networks []DockerNetwork `json:"networks"`
	}
	if err := a.dsmCall(ctx, "SYNO.Docker.Network", "list", 1, nil, &data); err != nil {
		return nil, err
	}
	if len(data.Network) > 0 {
		return data.Network, nil
	}
	if data.Networks != nil {
		return data.Networks, nil
	}
	return []DockerNetwork{}, nil
}

// DockerProjects lists Container Manager Compose projects (handles DSM data:null gracefully).
func (a *Session) DockerProjects(ctx context.Context) ([]DockerProject, error) {
	var raw json.RawMessage
	err := a.dsmCall(ctx, "SYNO.Docker.Project", "list", 1, nil, &raw)
	if err != nil {
		if err == openlist.ErrUpstream {
			// DSM returns data: null when zero Compose projects exist.
			return []DockerProject{}, nil
		}
		return nil, err
	}
	var direct []DockerProject
	if json.Unmarshal(raw, &direct) == nil {
		return direct, nil
	}
	var wrapped struct {
		Projects []DockerProject `json:"projects"`
		Array    []DockerProject `json:"_array"`
	}
	if json.Unmarshal(raw, &wrapped) == nil {
		if len(wrapped.Projects) > 0 {
			return wrapped.Projects, nil
		}
		if len(wrapped.Array) > 0 {
			return wrapped.Array, nil
		}
	}
	return []DockerProject{}, nil
}

// FileStationList lists DSM File Station shares (when folderPath is empty or "/") or a folder's contents.
func (a *Session) FileStationList(ctx context.Context, folderPath string, offset, limit int) (FileStationPage, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	const api = "SYNO.FileStation.List"
	type fsNode struct {
		Path       string `json:"path"`
		Name       string `json:"name"`
		IsDir      bool   `json:"isdir"`
		Additional struct {
			RealPath string `json:"real_path"`
			Size     int64  `json:"size"`
			Owner    struct {
				User string `json:"user"`
			} `json:"owner"`
			Time struct {
				MTime int64 `json:"mtime"`
			} `json:"time"`
			MountType string `json:"mount_point_type"`
		} `json:"additional"`
	}
	clean := strings.TrimSpace(folderPath)
	if clean == "" || clean == "/" {
		var data struct {
			Offset int      `json:"offset"`
			Total  int      `json:"total"`
			Shares []fsNode `json:"shares"`
		}
		err := a.dsmCall(ctx, api, "list_share", 2, url.Values{
			"offset":         {strconv.Itoa(offset)},
			"limit":          {strconv.Itoa(limit)},
			"sort_by":        {a.encodeParam(api, "name")},
			"sort_direction": {a.encodeParam(api, "asc")},
			"additional":     {`["real_path","size","owner","time","volume_status"]`},
		}, &data)
		if err != nil {
			return FileStationPage{}, err
		}
		items := make([]FileStationItem, 0, len(data.Shares))
		for _, it := range data.Shares {
			items = append(items, FileStationItem{
				Path:      it.Path,
				Name:      it.Name,
				IsDir:     true,
				Size:      it.Additional.Size,
				RealPath:  it.Additional.RealPath,
				Owner:     it.Additional.Owner.User,
				Modified:  it.Additional.Time.MTime,
				MountType: it.Additional.MountType,
			})
		}
		total := data.Total
		if total == 0 {
			total = len(items)
		}
		return FileStationPage{Path: "/", Offset: data.Offset, Total: total, Items: items}, nil
	}

	if !strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") {
		return FileStationPage{}, os.ErrInvalid
	}
	var data struct {
		Offset int      `json:"offset"`
		Total  int      `json:"total"`
		Files  []fsNode `json:"files"`
	}
	err := a.dsmCall(ctx, api, "list", 2, url.Values{
		"folder_path":    {a.encodeParam(api, clean)},
		"offset":         {strconv.Itoa(offset)},
		"limit":          {strconv.Itoa(limit)},
		"sort_by":        {a.encodeParam(api, "name")},
		"sort_direction": {a.encodeParam(api, "asc")},
		"additional":     {`["real_path","size","owner","time","type"]`},
	}, &data)
	if err != nil {
		return FileStationPage{}, err
	}
	items := make([]FileStationItem, 0, len(data.Files))
	for _, it := range data.Files {
		items = append(items, FileStationItem{
			Path:     it.Path,
			Name:     it.Name,
			IsDir:    it.IsDir,
			Size:     it.Additional.Size,
			RealPath: it.Additional.RealPath,
			Owner:    it.Additional.Owner.User,
			Modified: it.Additional.Time.MTime,
		})
	}
	total := data.Total
	if total == 0 {
		total = len(items)
	}
	return FileStationPage{Path: clean, Offset: data.Offset, Total: total, Items: items}, nil
}

func fotoPrefix(space string) (apiPrefix, thumbSeg, normSpace string) {
	if strings.EqualFold(space, "shared") {
		return "SYNO.FotoTeam", "t", "shared"
	}
	return "SYNO.Foto", "p", "personal"
}

// PhotosCapabilities probes Synology Photos Personal & Shared Space availability
// (distinguishing DSM error 801 disabled Team Space from an empty space).
func (a *Session) PhotosCapabilities(ctx context.Context) (PhotosCapabilities, error) {
	var out PhotosCapabilities
	var userInfo struct {
		Enabled bool   `json:"enabled"`
		Name    string `json:"name"`
	}
	if err := a.dsmCall(ctx, "SYNO.Foto.UserInfo", "me", 1, nil, &userInfo); err == nil {
		out.PersonalAvailable = userInfo.Enabled || a.hasCap("SYNO.Foto.Browse.Item")
		out.UserDisplayName = userInfo.Name
	} else if a.hasCap("SYNO.Foto.Browse.Item") {
		out.PersonalAvailable = true
	}

	if a.hasCap("SYNO.FotoTeam.Browse.Item") {
		var ts struct {
			Enabled bool `json:"enabled"`
		}
		err := a.dsmCall(ctx, "SYNO.Foto.Setting.TeamSpace", "get", 1, nil, &ts)
		if err == nil {
			out.SharedAvailable = ts.Enabled
			out.SharedDisabledByServer = !ts.Enabled
		} else {
			var apiErr dsmAPIError
			if errors.As(err, &apiErr) && apiErr.Code == 801 {
				out.SharedDisabledByServer = true
			}
		}
	}
	return out, nil
}

// PhotosItems lists Synology Photos timeline/filtered items from Personal or Shared Space.
func (a *Session) PhotosItems(ctx context.Context, q PhotoQuery) ([]PhotoItem, error) {
	prefix, _, space := fotoPrefix(q.Space)
	if q.Offset < 0 {
		q.Offset = 0
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 100
	}
	const itemAdditional = `["thumbnail","resolution","orientation","video_convert","video_meta","provider_user_id","exif","tag","geocoding_id","address","person"]`

	var data struct {
		List []struct {
			ID         int    `json:"id"`
			Filename   string `json:"filename"`
			Filesize   int64  `json:"filesize"`
			Time       int64  `json:"time"`
			Type       string `json:"type"`
			FolderID   int    `json:"folder_id"`
			Additional struct {
				Resolution struct {
					Width  int `json:"width"`
					Height int `json:"height"`
				} `json:"resolution"`
				Thumbnail struct {
					UnitID   int    `json:"unit_id"`
					CacheKey string `json:"cache_key"`
				} `json:"thumbnail"`
				VideoMeta struct {
					Duration int64 `json:"duration"`
				} `json:"video_meta"`
			} `json:"additional"`
		} `json:"list"`
	}

	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		api := prefix + ".Search.Search"
		err := a.dsmCall(ctx, api, "list_item", 1, url.Values{
			"keyword":    {a.encodeParam(api, kw)},
			"offset":     {strconv.Itoa(q.Offset)},
			"limit":      {strconv.Itoa(q.Limit)},
			"additional": {itemAdditional},
		}, &data)
		if err != nil {
			return nil, err
		}
	} else {
		api := prefix + ".Browse.Item"
		params := url.Values{
			"offset":     {strconv.Itoa(q.Offset)},
			"limit":      {strconv.Itoa(q.Limit)},
			"additional": {itemAdditional},
		}
		if q.AlbumID > 0 {
			params.Set("album_id", strconv.Itoa(q.AlbumID))
		}
		if q.PersonID > 0 {
			params.Set("person_id", strconv.Itoa(q.PersonID))
		}
		if q.PlaceID > 0 {
			params.Set("geocoding_id", strconv.Itoa(q.PlaceID))
		}
		if q.ThemeID > 0 {
			params.Set("concept_id", strconv.Itoa(q.ThemeID))
		}
		if q.FolderID > 0 {
			params.Set("folder_id", strconv.Itoa(q.FolderID))
		}
		if err := a.dsmCall(ctx, api, "list", 4, params, &data); err != nil {
			return nil, err
		}
	}

	out := make([]PhotoItem, 0, len(data.List))
	for _, it := range data.List {
		unitID := it.Additional.Thumbnail.UnitID
		if unitID == 0 {
			unitID = it.ID
		}
		kind := it.Type
		if kind == "" {
			kind = "photo"
		}
		out = append(out, PhotoItem{
			ID:         it.ID,
			Filename:   it.Filename,
			Type:       kind,
			FileSize:   it.Filesize,
			TakenUnix:  it.Time,
			Width:      it.Additional.Resolution.Width,
			Height:     it.Additional.Resolution.Height,
			UnitID:     unitID,
			CacheKey:   it.Additional.Thumbnail.CacheKey,
			Space:      space,
			Source:     "synology_photos",
			FolderID:   it.FolderID,
			DurationMs: it.Additional.VideoMeta.Duration,
		})
	}
	return out, nil
}

// PhotosAlbums lists Synology Photos albums.
func (a *Session) PhotosAlbums(ctx context.Context, offset, limit int) ([]PhotoAlbum, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	var data struct {
		List []struct {
			ID         int    `json:"id"`
			Name       string `json:"name"`
			ItemCount  int    `json:"item_count"`
			Type       string `json:"type"`
			Shared     bool   `json:"shared"`
			Additional struct {
				Thumbnail struct {
					UnitID   int    `json:"unit_id"`
					CacheKey string `json:"cache_key"`
				} `json:"thumbnail"`
			} `json:"additional"`
		} `json:"list"`
	}
	if err := a.dsmCall(ctx, "SYNO.Foto.Browse.Album", "list", 4, url.Values{
		"offset":     {strconv.Itoa(offset)},
		"limit":      {strconv.Itoa(limit)},
		"additional": {`["thumbnail","sharing_info"]`},
	}, &data); err != nil {
		return nil, err
	}
	out := make([]PhotoAlbum, 0, len(data.List))
	for _, it := range data.List {
		t := it.Type
		if t == "" {
			t = "normal"
		}
		out = append(out, PhotoAlbum{
			ID:            it.ID,
			Name:          it.Name,
			ItemCount:     it.ItemCount,
			Type:          t,
			Shared:        it.Shared,
			CoverUnitID:   it.Additional.Thumbnail.UnitID,
			CoverCacheKey: it.Additional.Thumbnail.CacheKey,
		})
	}
	return out, nil
}

// PhotosPeople lists recognized people in Synology Photos Personal or Shared Space.
func (a *Session) PhotosPeople(ctx context.Context, space string) ([]PhotoFacet, error) {
	prefix, _, norm := fotoPrefix(space)
	var data struct {
		List []struct {
			ID         int    `json:"id"`
			Name       string `json:"name"`
			ItemCount  int    `json:"item_count"`
			Show       *bool  `json:"show"`
			Additional struct {
				Thumbnail struct {
					UnitID   int    `json:"unit_id"`
					CacheKey string `json:"cache_key"`
				} `json:"thumbnail"`
			} `json:"additional"`
		} `json:"list"`
	}
	if err := a.dsmCall(ctx, prefix+".Browse.Person", "list", 1, url.Values{
		"offset":     {"0"},
		"limit":      {"200"},
		"show_more":  {"true"},
		"additional": {`["thumbnail"]`},
	}, &data); err != nil {
		return nil, err
	}
	out := make([]PhotoFacet, 0, len(data.List))
	for _, it := range data.List {
		if it.Show != nil && !*it.Show {
			continue
		}
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = fmt.Sprintf("人物 #%d", it.ID)
		}
		out = append(out, PhotoFacet{
			ID:            it.ID,
			Name:          name,
			ItemCount:     it.ItemCount,
			Space:         norm,
			CoverUnitID:   it.Additional.Thumbnail.UnitID,
			CoverCacheKey: it.Additional.Thumbnail.CacheKey,
		})
	}
	return out, nil
}

// PhotosPlaces lists geocoded places in Synology Photos Personal or Shared Space.
func (a *Session) PhotosPlaces(ctx context.Context, space string) ([]PhotoFacet, error) {
	prefix, _, norm := fotoPrefix(space)
	var data struct {
		List []struct {
			ID        int    `json:"id"`
			Name      string `json:"name"`
			ItemCount int    `json:"item_count"`
		} `json:"list"`
	}
	if err := a.dsmCall(ctx, prefix+".Browse.Geocoding", "list", 1, url.Values{
		"offset": {"0"},
		"limit":  {"200"},
	}, &data); err != nil {
		return nil, err
	}
	out := make([]PhotoFacet, 0, len(data.List))
	for _, it := range data.List {
		out = append(out, PhotoFacet{ID: it.ID, Name: it.Name, ItemCount: it.ItemCount, Space: norm})
	}
	return out, nil
}

// PhotosThemes lists AI/concept themes in Synology Photos Personal or Shared Space.
func (a *Session) PhotosThemes(ctx context.Context, space string) ([]PhotoFacet, error) {
	prefix, _, norm := fotoPrefix(space)
	var data struct {
		List []struct {
			ID        int    `json:"id"`
			Name      string `json:"name"`
			ItemCount int    `json:"item_count"`
		} `json:"list"`
	}
	if err := a.dsmCall(ctx, prefix+".Browse.Concept", "list", 2, url.Values{
		"offset": {"0"},
		"limit":  {"200"},
	}, &data); err != nil {
		return nil, err
	}
	out := make([]PhotoFacet, 0, len(data.List))
	for _, it := range data.List {
		out = append(out, PhotoFacet{ID: it.ID, Name: it.Name, ItemCount: it.ItemCount, Space: norm})
	}
	return out, nil
}

// PhotosThumbnail proxies a Synology Photos thumbnail with DSM Cookie + X-SYNO-TOKEN headers.
func (a *Session) PhotosThumbnail(ctx context.Context, space string, unitID int, cacheKey, size string) ([]byte, string, error) {
	if a.Kind != "dsm" || unitID <= 0 {
		return nil, "", os.ErrInvalid
	}
	switch size {
	case "sm", "m", "xl":
	default:
		size = "m"
	}
	prefix, thumbSeg, _ := fotoPrefix(space)
	if strings.TrimSpace(cacheKey) == "" {
		cacheKey = fmt.Sprintf("%d_0", unitID)
	}
	q := url.Values{
		"api":       {prefix + ".Thumbnail"},
		"version":   {"2"},
		"method":    {"get"},
		"id":        {strconv.Itoa(unitID)},
		"cache_key": {`"` + strings.ReplaceAll(cacheKey, `"`, "") + `"`},
		"type":      {`"unit"`},
		"size":      {`"` + size + `"`},
	}
	endpoint := fmt.Sprintf("/synofoto/api/v2/%s/Thumbnail/get?%s", thumbSeg, q.Encode())
	data, res, err := a.request(ctx, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	ct := res.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "image/") {
		ct = "image/jpeg"
	}
	return data, ct, nil
}
