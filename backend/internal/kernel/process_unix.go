//go:build !windows

package kernel

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func configureSubprocess(_ *exec.Cmd) {}

func terminateSubprocess(ctx context.Context, cmd *exec.Cmd, done <-chan struct{}) error {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	case <-timer.C:
	}
	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	return nil
}
