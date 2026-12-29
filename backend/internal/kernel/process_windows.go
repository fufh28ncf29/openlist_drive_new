//go:build windows

package kernel

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func configureSubprocess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
}

func terminateSubprocess(ctx context.Context, cmd *exec.Cmd, done <-chan struct{}) error {
	_ = cmd.Process.Kill()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	case <-timer.C:
	}
	return nil
}
