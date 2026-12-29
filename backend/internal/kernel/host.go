package kernel

import (
	"context"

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
	report(Health{State: "starting", Stage: "configure"})
	if err := e.Configure(dir); err != nil {
		return err
	}
	report(Health{State: "starting", Stage: "profile_preflight"})
	initCore := func() error {
		report(Health{State: "starting", Stage: "kernel_init"})
		return e.Init(ctx, report)
	}
	return ios.Guard(dir, e.InstallExitGuard, initCore)
}

func (e Embedded) Connection() (string, string) {
	if h, ok := e.Host.(interface{ Connection() (string, string) }); ok {
		return h.Connection()
	}
	return "", ""
}
