// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliancetest

import (
	"context"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// Part fakes a module's part of a person's data. Its erasure is recorded in
// M's Calls as its Name (its traces as "<Name> traces"), so the order
// against the core shows, and fails as M.Fail names it.
type Part struct {
	Name  string
	Stage module.Stage
	M     *Modules
	// Kept is what Prepare returns; Erased the Kept each Erase was given.
	Kept   []byte
	Erased [][]byte
	// Traced are the visitors' traces Traces was given.
	Traced []module.Erasure
	// Retained are the retentions the sweep asked for.
	Retained []module.Retention
	// Field and Items are what Export writes.
	Field string
	Items []any
	mu    sync.Mutex
}

// Registered is the part as the module list registers it.
func (p *Part) Registered() module.PersonalPart {
	return module.PersonalPart{Module: p.Name,
		Stage:   p.Stage,
		Prepare: func(context.Context, uuid.UUID) ([]byte, error) { return p.Kept, nil },
		Traces: func(_ context.Context, e module.Erasure) error {
			p.mu.Lock()
			p.Traced = append(p.Traced, e)
			p.mu.Unlock()
			return p.M.call(p.Name + " traces")
		},
		Erase: func(_ context.Context, e module.Erasure) error {
			if err := p.M.call(p.Name); err != nil {
				return err
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			p.Erased = append(p.Erased, e.Kept)
			return nil
		},
		Export: func(context.Context, uuid.UUID) (func(module.ExportWriter), error) {
			return func(w module.ExportWriter) { w.Items(p.Field, module.All(p.Items, func(v any) any { return v })) }, nil
		},
		Retain: func(_ context.Context, r module.Retention) (module.Removed, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.Retained = append(p.Retained, r)
			return module.Removed{p.Name: 1}, nil
		},
	}
}
