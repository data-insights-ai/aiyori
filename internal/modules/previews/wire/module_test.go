// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/wire"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"
)

// Outside a demo the module implements chat's port, hears of message
// changes and starts its worker.
func TestTheModuleImplementsChatsPortAndStartsItsWorker(t *testing.T) {
	var tasks []string
	core := module.Core{
		Events: outboxtest.Discard(), Logger: slog.New(slog.DiscardHandler),
		Background: func(name string, _ func(context.Context) error) { tasks = append(tasks, name) },
	}
	p, err := wire.Module().Configure(&module.Env{})(core)
	if err != nil || p.Ports.Previews == nil || len(p.Hears) != 3 || p.API == nil || len(tasks) != 1 {
		t.Errorf("provides %+v, tasks %v, %v", p, tasks, err)
	}
}
