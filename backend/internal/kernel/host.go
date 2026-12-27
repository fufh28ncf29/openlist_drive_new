package kernel

import (
	"context"
	"runtime"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/kernel/ios"
)

// Host is supplied by the native linker adapter, never by HTTP clients.
// The host owns driver registration, SetConfigData, Init and logger cleanup.
type Host interface {
	Configure(string) error
	InstallExitGuard(func(int)) func(bool)
	Init(context.Context, func(Health)) error
	Stop(context.Context) error
}

type Embedded struct{ Host }

func (e Embedded) Start(ctx context.Context, dir string, report func(Health)) error {
	if err := e.Configure(dir); err != nil {
		return err
	}
	initCore := func() error { return e.Init(ctx, report) }
	if runtime.GOOS == "ios" {
		return ios.Guard(dir, e.InstallExitGuard, initCore)
	}
	return initCore()
}
