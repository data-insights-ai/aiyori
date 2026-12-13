// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"time"
)

// Switches say whether an admin lets a module, or a part of its outside
// work, take work now (internal/app/switches): by the module's name
// ("integrations") or the part's (Part). They change at runtime, so a
// module asks at the moment it would start the work, never once at build.
type Switches interface {
	On(name string) bool
	// Changed is closed at the next change of any switch.
	Changed() <-chan struct{}
}

// Part is the switch's name of a module's part (Module.Switches): the
// module's name, a dot and the part's.
func Part(module, part string) string { return module + "." + part }

// On says whether the switch name is on; a core without switches (a
// test's, a command's) has every one on.
func (c Core) On(name string) bool { return c.Switches == nil || c.Switches.On(name) }

// gate is the switch a module's background task runs under.
type gate struct {
	switches Switches
	name     string
}

type gateKey struct{}

// Open says whether a round of background work may start now: false
// while the module whose task ctx belongs to is switched off. Every,
// Round and Gated ask it before each round, so a loop keeps running
// through a switch-off and only its rounds wait; a round under way
// finishes. A task outside a switched module (the core's, a cleanup's,
// a test's) is always open.
func Open(ctx context.Context) bool {
	g, ok := ctx.Value(gateKey{}).(gate)
	return !ok || g.switches.On(g.name)
}

// Cleanup marks a module's background task that deletes data at its
// time to live (expired files, keys, logs, visitors): it runs whatever
// the module's switch says, since personal data must go when its time
// is up.
func Cleanup(task func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		return task(context.WithValue(ctx, gateKey{}, nil))
	}
}

// Gated is a round of a loop the module does not run through Every (a
// batch worker's function): it is skipped while Open says no.
func Gated(round func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		if !Open(ctx) {
			return nil
		}
		return round(ctx)
	}
}

// switched is the core a module m is built with: its Background tasks
// run under m's switch (Open). A task is started once and never
// restarted, so a loop that refuses a second start (a batch worker, a
// key provider) lives through any number of switch-offs.
func (c Core) switched(m Module) Core {
	if c.Switches == nil || c.Background == nil || m.AlwaysOn {
		return c
	}
	background, g := c.Background, gate{switches: c.Switches, name: m.Name}
	c.Background = func(name string, task func(context.Context) error) {
		background(name, func(ctx context.Context) error { return task(context.WithValue(ctx, gateKey{}, g)) })
	}
	return c
}

// Every runs step at once and then every interval until ctx ends: a
// round of the core's or a module's in the background. A round whose
// module is switched off is skipped (Open).
func Every(ctx context.Context, every time.Duration, step func(context.Context)) error {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if Open(ctx) {
			step(ctx)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			// A tick ready with the end is not taken: select picks either.
			if ctx.Err() != nil {
				return nil
			}
		}
	}
}
