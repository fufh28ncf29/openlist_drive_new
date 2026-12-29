// Package ios contains the LiveContainer preparation boundary. No imports of
// the pinned OpenList tree are required to exercise it on a desktop.
package ios

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
)

var ErrPrepare = errors.New("profile_preflight")

func generated(old, dir, tail string) bool {
	const base = "/Library/Application Support/"
	if strings.HasSuffix(old, base+"OpenList/"+tail) {
		return true
	}
	for _, profile := range []string{"profile", "profile-dev"} {
		suffix := "/" + profile + "/OpenList"
		if strings.HasSuffix(dir, suffix) && strings.Contains(old, base) && strings.HasSuffix(old, suffix+"/"+tail) {
			return true
		}
	}
	return false
}

// PrepareDir validates writability and safely repairs relocated container paths.
func PrepareDir(dir string) error {
	if err := drivePrepare(dir); err != nil {
		return errors.Join(ErrPrepare, err)
	}
	return nil
}

// Repair only generated paths from a previous iOS sandbox. Never substitute a
// missing database with an empty one or change a custom storage location.
func drivePrepare(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("本机数据目录必须是绝对路径")
	}
	probe, err := os.CreateTemp(dir, ".drive-write-*")
	if err != nil {
		return errors.New("Go 无法写入本机数据目录")
	}
	probe.Close()
	os.Remove(probe.Name())
	file := filepath.Join(dir, "config.json")
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errors.New("无法读取本机配置，已保留原文件")
	}
	var config map[string]json.RawMessage
	if json.Unmarshal(raw, &config) != nil || config == nil {
		return errors.New("本机 config.json 无效，已保留原文件")
	}
	changed := false
	for _, key := range []struct{ group, name, tail string }{
		{"database", "db_file", "data.db"},
		{"", "temp_dir", "temp"},
		{"", "bleve_dir", "bleve"},
		{"log", "name", "log/log.log"},
	} {
		target := config
		if key.group != "" {
			target = nil
			if json.Unmarshal(config[key.group], &target) != nil {
				continue
			}
		}
		var old string
		dst := filepath.Join(dir, key.tail)
		if json.Unmarshal(target[key.name], &old) != nil || !path.IsAbs(old) ||
			!generated(old, dir, key.tail) || old == dst {
			continue
		}
		if key.group == "database" {
			if info, err := os.Lstat(dst); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				return errors.New("检测到容器路径改变，当前目录没有原 data.db，已保留原配置")
			}
		}
		target[key.name], _ = json.Marshal(dst)
		if key.group != "" {
			config[key.group], _ = json.Marshal(target)
		}
		changed = true
	}
	if !changed {
		return nil
	}
	body, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return errors.New("配置迁移失败")
	}
	tmp, err := os.CreateTemp(dir, ".drive-config-*")
	if err != nil {
		return errors.New("无法创建临时配置")
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(body)
	if tmp.Close() != nil || writeErr != nil || os.Rename(tmp.Name(), file) != nil {
		return errors.New("无法保存新容器路径，已保留原配置")
	}
	return nil
}

var boot struct {
	sync.Mutex
	attempted bool
}

// Guard runs after SetConfigData. The adapter installs temporary ExitFunc hooks
// on both OpenList loggers and returns a cleanup restoring the old hooks on
// failure and retaining upstream's installed mobile callback on success.
// Recovery covers the caller goroutine only, never other goroutines or os.Exit.
func Guard(dir string, install func(func(int)) func(bool), initCore func() error) (err error) {
	boot.Lock()
	defer boot.Unlock()
	if boot.attempted {
		return errors.New("restart_required")
	}
	if err = drivePrepare(dir); err != nil {
		return errors.Join(ErrPrepare, err)
	}
	boot.attempted = true
	if runtime.GOOS == "ios" {
		runtime.GOMAXPROCS(2)
		debug.SetMemoryLimit(128 << 20)
	}
	var cleanup func(bool)
	defer func() {
		if recover() != nil {
			err = errors.New("OpenList initialization aborted")
		}
		if cleanup != nil {
			cleanup(err == nil)
		}
	}()
	cleanup = install(func(int) { panic("bootstrap exit") })
	return initCore()
}
