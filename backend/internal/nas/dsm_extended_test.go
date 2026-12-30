package nas

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
)

func TestQuickConnectDirectAndVerifiedRelay(t *testing.T) {
	serverID := "syno-test-server-42"
	sum := md5.Sum([]byte(serverID))
	expectedEzid := hex.EncodeToString(sum[:])

	mode := "direct"
	badEzid := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/webman/pingpong.cgi") {
			ez := expectedEzid
			if badEzid {
				ez = "00000000000000000000000000000000"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "ezid": ez})
			return
		}
		var req []map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		cmd, _ := req[0]["command"].(string)
		switch cmd {
		case "get_server_info":
			if mode == "direct" {
				_ = json.NewEncoder(w).Encode([]map[string]any{{
					"errno":   0,
					"server":  map[string]any{"ds_state": "CONNECTED", "serverID": serverID},
					"service": map[string]any{"port": 5001},
					"smartdns": map[string]any{
						"lan":  []string{"192-168-1-20.home-nas.direct.quickconnect.to"},
						"host": "home-nas.direct.quickconnect.to",
					},
					"env": map[string]any{"control_host": "us.quickconnect.to"},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"errno":   0,
				"server":  map[string]any{"ds_state": "CONNECTED", "serverID": serverID},
				"service": map[string]any{"port": 0},
				"env":     map[string]any{"control_host": "us.quickconnect.to"},
			}})
		case "request_tunnel":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"errno":   0,
				"server":  map[string]any{"serverID": serverID, "pingpong_path": "/webman/pingpong.cgi?action=cors"},
				"service": map[string]any{"relay_ip": "1.2.3.4", "relay_port": 443},
				"env":     map[string]any{"relay_region": "us3", "control_host": "us.quickconnect.to"},
			}})
		}
	}))
	defer srv.Close()

	res := &QuickConnectResolver{
		Client:       srv.Client(),
		ControlURLs:  []string{srv.URL + "/Serv.php"},
		TrustAllHost: true,
		RelayBaseFn:  func(_, pingPath string) string { return srv.URL + pingPath },
	}
	if !IsQuickConnectID("Home_NAS-01") || IsQuickConnectID("https://bad.host") {
		t.Fatal("QuickConnect ID validator mismatch")
	}

	// Direct LAN + WAN resolution.
	got, err := res.Resolve(context.Background(), "home-nas", true)
	if err != nil || len(got.Endpoints) != 2 || got.Endpoints[0].Kind != "lan" || got.Endpoints[1].Kind != "wan" {
		t.Fatalf("unexpected direct resolution: %+v (%v)", got, err)
	}

	// Verified official relay with matching MD5(serverID).
	mode = "relay"
	got, err = res.Resolve(context.Background(), "home-nas", true)
	if err != nil || len(got.Endpoints) != 1 || got.Endpoints[0].Host != "home-nas.us3.quickconnect.to" {
		t.Fatalf("unexpected relay resolution: %+v (%v)", got, err)
	}

	// Identity mismatch MUST refuse credentials.
	badEzid = true
	_, err = res.Resolve(context.Background(), "home-nas", true)
	if err == nil || !strings.Contains(err.Error(), "身份校验失败") {
		t.Fatalf("expected identity mismatch rejection, got %v", err)
	}
}

func TestDSMAuthV7DockerFileStationAndPhotos(t *testing.T) {
	var seenSynoToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/synofoto/api/v2/") {
			if r.Header.Get("X-SYNO-TOKEN") != "tok-syno-77" {
				w.WriteHeader(403)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
			return
		}
		if r.URL.Path == "/webapi/query.cgi" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"SYNO.API.Auth":               map[string]any{"path": "entry.cgi", "minVersion": 3, "maxVersion": 7},
					"SYNO.Docker.Container.Log":   map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1, "requestFormat": "JSON"},
					"SYNO.Docker.Image":           map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1},
					"SYNO.Docker.Network":         map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1},
					"SYNO.Docker.Project":         map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1},
					"SYNO.FileStation.List":       map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 2},
					"SYNO.Foto.UserInfo":          map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1},
					"SYNO.Foto.Setting.TeamSpace": map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1},
					"SYNO.Foto.Browse.Item":       map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 4},
					"SYNO.FotoTeam.Browse.Item":   map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 4},
					"SYNO.Foto.Browse.Album":      map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 4},
					"SYNO.Foto.Browse.Person":     map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1},
					"SYNO.Foto.Browse.Geocoding":  map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 1},
					"SYNO.Foto.Browse.Concept":    map[string]any{"path": "entry.cgi", "minVersion": 1, "maxVersion": 2},
				},
			})
			return
		}
		_ = r.ParseForm()
		api := r.FormValue("api")
		method := r.FormValue("method")
		if api != "SYNO.API.Auth" {
			seenSynoToken = r.Header.Get("X-SYNO-TOKEN")
		}
		switch api {
		case "SYNO.API.Auth":
			if r.FormValue("version") != "7" || r.FormValue("enable_syno_token") != "yes" {
				t.Errorf("expected Auth v7 with enable_syno_token=yes, got v=%s", r.FormValue("version"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"sid": "sid-99", "synotoken": "tok-syno-77"}})
		case "SYNO.Docker.Container.Log":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"logs": []map[string]any{{"created": "2026-12-30T10:00:00Z", "stream": "stdout", "text": "openlist started"}}}})
		case "SYNO.Docker.Image":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"images": []map[string]any{{"id": "img1", "repository": "openlistteam/openlist", "tags": []string{"latest"}, "size": 52428800, "upgradable": true}}}})
		case "SYNO.Docker.Network":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"network": []map[string]any{{"id": "net1", "name": "bridge", "driver": "bridge", "subnet": "172.17.0.0/16"}}}})
		case "SYNO.Docker.Project":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"projects": []map[string]any{{"id": "prj1", "name": "media-stack", "status": "RUNNING"}}}})
		case "SYNO.FileStation.List":
			if method == "list_share" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"offset": 0, "total": 1, "shares": []map[string]any{{"path": "/photo", "name": "photo", "isdir": true}}}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"offset": 0, "total": 1, "files": []map[string]any{{"path": "/photo/trip.jpg", "name": "trip.jpg", "isdir": false, "additional": map[string]any{"size": 2048}}}}})
			}
		case "SYNO.Foto.UserInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"enabled": true, "name": "家庭相册"}})
		case "SYNO.Foto.Setting.TeamSpace":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"enabled": true}})
		case "SYNO.Foto.Browse.Item", "SYNO.FotoTeam.Browse.Item":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"list": []map[string]any{{
				"id": 101, "filename": "IMG_9001.JPG", "filesize": 4096, "time": 1735555200, "type": "photo",
				"additional": map[string]any{
					"resolution": map[string]any{"width": 4032, "height": 3024},
					"thumbnail":  map[string]any{"unit_id": 501, "cache_key": "501_1735555200"},
				},
			}}}})
		case "SYNO.Foto.Browse.Album":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"list": []map[string]any{{"id": 7, "name": "京都旅行", "item_count": 42, "type": "normal", "shared": false}}}})
		case "SYNO.Foto.Browse.Person":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"list": []map[string]any{{"id": 3, "name": "小明", "item_count": 12}}}})
		case "SYNO.Foto.Browse.Geocoding":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"list": []map[string]any{{"id": 9, "name": "东京", "item_count": 18}}}})
		case "SYNO.Foto.Browse.Concept":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"list": []map[string]any{{"id": 11, "name": "日落", "item_count": 8}}}})
		}
	}))
	defer srv.Close()

	mgr := &Manager{}
	svc := Service{ID: "dsm-1", Kind: "dsm", Endpoints: []Endpoint{{ID: "ep1", Kind: "lan", URL: srv.URL, Priority: 0}}}
	auth, err := mgr.Login(context.Background(), svc, openlist.Login{Username: "admin", Password: "secret"})
	if err != nil || auth.State != "authenticated" {
		t.Fatalf("DSM login failed: %+v (%v)", auth, err)
	}
	sess, err := mgr.Use(svc)
	if err != nil {
		t.Fatal(err)
	}

	logs, err := sess.ContainerLogs(context.Background(), "openlist", 50)
	if err != nil || len(logs) != 1 || logs[0].Message != "openlist started" {
		t.Fatalf("unexpected container logs: %+v (%v)", logs, err)
	}
	if seenSynoToken != "tok-syno-77" {
		t.Fatalf("expected X-SYNO-TOKEN header on DSM requests, got %q", seenSynoToken)
	}
	imgs, err := sess.DockerImages(context.Background())
	if err != nil || len(imgs) != 1 || imgs[0].Repository != "openlistteam/openlist" {
		t.Fatalf("unexpected images: %+v (%v)", imgs, err)
	}
	nets, err := sess.DockerNetworks(context.Background())
	if err != nil || len(nets) != 1 || nets[0].Name != "bridge" {
		t.Fatalf("unexpected networks: %+v (%v)", nets, err)
	}
	prjs, err := sess.DockerProjects(context.Background())
	if err != nil || len(prjs) != 1 || prjs[0].Name != "media-stack" {
		t.Fatalf("unexpected projects: %+v (%v)", prjs, err)
	}
	shares, err := sess.FileStationList(context.Background(), "", 0, 50)
	if err != nil || len(shares.Items) != 1 || shares.Items[0].Path != "/photo" {
		t.Fatalf("unexpected File Station shares: %+v (%v)", shares, err)
	}
	files, err := sess.FileStationList(context.Background(), "/photo", 0, 50)
	if err != nil || len(files.Items) != 1 || files.Items[0].Name != "trip.jpg" {
		t.Fatalf("unexpected File Station list: %+v (%v)", files, err)
	}

	caps, err := sess.PhotosCapabilities(context.Background())
	if err != nil || !caps.PersonalAvailable || !caps.SharedAvailable {
		t.Fatalf("unexpected photos caps: %+v (%v)", caps, err)
	}
	items, err := sess.PhotosItems(context.Background(), PhotoQuery{Space: "shared", Limit: 50})
	if err != nil || len(items) != 1 || items[0].Space != "shared" || items[0].Source != "synology_photos" {
		t.Fatalf("unexpected photos items: %+v (%v)", items, err)
	}
	albums, err := sess.PhotosAlbums(context.Background(), 0, 50)
	if err != nil || len(albums) != 1 || albums[0].Name != "京都旅行" {
		t.Fatalf("unexpected albums: %+v (%v)", albums, err)
	}
	people, err := sess.PhotosPeople(context.Background(), "personal")
	if err != nil || len(people) != 1 || people[0].Name != "小明" {
		t.Fatalf("unexpected people: %+v (%v)", people, err)
	}
	places, err := sess.PhotosPlaces(context.Background(), "personal")
	if err != nil || len(places) != 1 || places[0].Name != "东京" {
		t.Fatalf("unexpected places: %+v (%v)", places, err)
	}
	themes, err := sess.PhotosThemes(context.Background(), "personal")
	if err != nil || len(themes) != 1 || themes[0].Name != "日落" {
		t.Fatalf("unexpected themes: %+v (%v)", themes, err)
	}
	thumb, ct, err := sess.PhotosThumbnail(context.Background(), "personal", 501, "501_1735555200", "m")
	if err != nil || len(thumb) != 4 || ct != "image/jpeg" {
		t.Fatalf("unexpected photos thumbnail: len=%d ct=%s err=%v", len(thumb), ct, err)
	}
}
