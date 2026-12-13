// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/wire/wiretest"
)

// The module implements chat's port in the api and, as a work of ports
// alone, in the work role, starts its purge and offers its service to the
// modules that need it.
func TestTheModuleImplementsChatsPortAndStartsItsPurge(t *testing.T) {
	var tasks []string
	core := module.Core{Logger: slog.New(slog.DiscardHandler), Background: func(name string, _ func(context.Context) error) { tasks = append(tasks, name) }}
	m := wiretest.Module()
	p, err := m.Configure(&module.Env{})(core)
	if err != nil || p.Ports.EmojiNames == nil || p.API == nil || !p.Personal.Keeps() || len(tasks) != 1 {
		t.Errorf("provides %+v, tasks %v, %v", p, tasks, err)
	}
	if s, ok := p.Offers.(*emoji.Service); !ok || s == nil {
		t.Errorf("offers %T", p.Offers)
	}
	works, err := module.BuildWork([]module.Module{m}, &module.Env{}, module.Core{})
	if err != nil || len(works) != 1 || works[0].Ports.EmojiNames == nil || works[0].Register != nil {
		t.Errorf("work %+v, %v", works, err)
	}
}
