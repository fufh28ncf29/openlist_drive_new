// Package kernel is the sole link seam for the pinned OpenList host.
package kernel

import "context"

type Health struct {
	State   string `json:"state"`
	Stage   string `json:"stage"`
	Version string `json:"version,omitempty"`
}

type Engine interface {
	// Start must respect cancellation and may report multiple fixed, non-secret stages.
	Start(context.Context, string, func(Health)) error
	Stop(context.Context) error
}

type Stub struct{}

func (Stub) Start(_ context.Context, _ string, report func(Health)) error {
	report(Health{State: "stopped", Stage: "stub_not_linked"})
	return nil
}

func (Stub) Stop(context.Context) error { return nil }
