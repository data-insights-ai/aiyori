// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/wire"
)

// The module answers its operations, declares its personal data, runs its
// round at REMINDERS_INTERVAL and offers its service with that pace; the
// work role gets the service too.
func TestTheModuleRunsItsRoundAndOffersItsService(t *testing.T) {
	t.Setenv("REMINDERS_INTERVAL", "2s")
	core := moduletest.Core(t)
	var tasks []string
	core.Background = func(name string, _ func(context.Context) error) { tasks = append(tasks, name) }
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(core)
	_, ok := p.Offers.(*reminders.Service)
	if err != nil || !ok || p.API == nil || !p.Personal.Keeps() || strings.Join(tasks, ",") != "reminders" {
		t.Errorf("provides %+v, tasks %v, %v", p, tasks, err)
	}
	w, err := m.Work(&module.Env{})(moduletest.Core(t))
	if _, ok := w.Offers.(*reminders.Service); err != nil || !ok {
		t.Errorf("works %+v, %v", w, err)
	}
}

// A REMINDERS_INTERVAL that is no positive duration stops the start.
func TestABadIntervalIsRefused(t *testing.T) {
	t.Setenv("REMINDERS_INTERVAL", "soon")
	env := &module.Env{}
	wire.Module().Configure(env)
	if err := env.Err(); err == nil || !strings.Contains(err.Error(), "REMINDERS_INTERVAL") {
		t.Errorf("a bad interval: %v", err)
	}
}
