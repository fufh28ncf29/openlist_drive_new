package tools

import (
	"strings"
	"testing"
)

func TestRcloneAutoTunerAndMountCommand(t *testing.T) {
	hwLow := HardwareProfile{TotalRAMBytes: 8 << 30, CacheFreeBytes: 20 << 30, CPUCount: 4}
	hwHigh := HardwareProfile{TotalRAMBytes: 32 << 30, CacheFreeBytes: 500 << 30, CPUCount: 12}

	// macOS Finder-safe streaming profile uses 1M chunk + 0 read-ahead.
	macStream := ComputeVFSPlan("streaming", "rclone_nfsmount", hwLow, true)
	if macStream.VFSReadChunkSizeMB != 1 || macStream.VFSReadAheadMB != 0 || macStream.VFSCacheMode != "full" {
		t.Fatalf("unexpected macOS streaming plan: %+v", macStream)
	}
	// Disk cap clamps cache to 20% of 20 GiB = 4096 MiB.
	if macStream.VFSCacheMaxSizeMB != 4096 {
		t.Fatalf("expected 4096 MiB disk cap on 20G free disk, got %d", macStream.VFSCacheMaxSizeMB)
	}

	// Windows high-throughput tier unlocks 50 GiB cap & 6 streams on 32G/12C host.
	winHigh := ComputeVFSPlan("high_throughput", "rclone_mount", hwHigh, false)
	if winHigh.VFSCacheMaxSizeMB != 51200 || winHigh.MultiThreadStreams != 6 || winHigh.Transfers != 6 {
		t.Fatalf("unexpected windows high_throughput plan: %+v", winHigh)
	}

	// Light preset uses writes cache mode.
	light := ComputeVFSPlan("light", "rclone_mount", hwHigh, false)
	if light.VFSCacheMode != "writes" || light.Transfers != 2 {
		t.Fatalf("unexpected light plan: %+v", light)
	}

	// BuildRcloneMountCommand must NEVER put plaintext password in argv.
	args, env, err := BuildRcloneMountCommand(MountRequest{
		Engine:     "rclone_nfsmount",
		Preset:     "streaming",
		WebDAVURL:  "http://127.0.0.1:5244/dav",
		Username:   "admin",
		Password:   "super-secret-dav-pass",
		RemotePath: "/Movies",
		MountPoint: "/tmp/mnt-openlist",
		BWLimit:    "20M",
		ReadOnly:   true,
	}, macStream, "127.0.0.1:5572", "drive", "rc-secret")
	if err != nil {
		t.Fatal(err)
	}
	joinedArgs := strings.Join(args, " ")
	if strings.Contains(joinedArgs, "super-secret-dav-pass") {
		t.Fatalf("plaintext WebDAV password leaked into argv: %s", joinedArgs)
	}
	if args[0] != "nfsmount" || args[1] != "openlist:Movies" {
		t.Fatalf("unexpected nfsmount args: %v", args[:3])
	}
	if !strings.Contains(joinedArgs, "--bwlimit 20M") || !strings.Contains(joinedArgs, "--read-only") {
		t.Fatalf("missing bwlimit or read-only flags: %s", joinedArgs)
	}
	hasPassEnv := false
	for _, e := range env {
		if strings.HasPrefix(e, "RCLONE_CONFIG_OPENLIST_PASS=") {
			if strings.Contains(e, "super-secret-dav-pass") {
				t.Fatalf("password in env was not obscured: %s", e)
			}
			hasPassEnv = true
		}
	}
	if !hasPassEnv {
		t.Fatal("missing obscured RCLONE_CONFIG_OPENLIST_PASS env var")
	}

	// Reject malformed bandwidth limits.
	if ValidBWLimit("10M;rm -rf /") || !ValidBWLimit("20M") || !ValidBWLimit("10M:2M") {
		t.Fatal("unexpected bwlimit validation result")
	}

	// Parse macOS /sbin/mount output and strip embedded credentials.
	mounts := ParseDarwinWebDAVMounts("http://admin:secret@127.0.0.1:5244/dav/ on /Volumes/dav (webdav, nodev, nosuid)\n/dev/disk3s1 on / (apfs, sealed)\n")
	if len(mounts) != 1 || mounts[0].MountPoint != "/Volumes/dav" || strings.Contains(mounts[0].SourceURL, "secret") {
		t.Fatalf("unexpected parsed macOS webdav mounts: %+v", mounts)
	}
}
