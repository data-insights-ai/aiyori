// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/wire"
)

// The module answers its operations, declares its personal data and runs
// its round at SCHEDULED_MESSAGES_INTERVAL; without the drafts and
// reminders it needs it fails.
func TestTheModuleRunsItsRoundOnWhatItNeeds(t *testing.T) {
	t.Setenv("SCHEDULED_MESSAGES_INTERVAL", "2s")
	core := moduletest.Core(t)
	if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
		t.Error("built without the drafts and reminders")
	}
	var tasks []string
	core.Background = func(name string, _ func(context.Context) error) { tasks = append(tasks, name) }
	core.Needed = map[string]any{
		drafts.ModuleName:    drafts.NewService(draftstest.NewStore(), core.ChatParts.Messages),
		reminders.ModuleName: reminders.NewService(reminderstest.NewStore(time.Now), core.Chat, core.Accounts()),
	}
	p, err := wire.Module().Configure(&module.Env{})(core)
	if err != nil || p.API == nil || !p.Personal.Keeps() || strings.Join(tasks, ",") != "scheduled-messages" {
		t.Errorf("provides %+v, tasks %v, %v", p, tasks, err)
	}
}

// A SCHEDULED_MESSAGES_INTERVAL that is no positive duration stops the
// start.
func TestABadIntervalIsRefused(t *testing.T) {
	t.Setenv("SCHEDULED_MESSAGES_INTERVAL", "soon")
	env := &module.Env{}
	wire.Module().Configure(env)
	if err := env.Err(); err == nil || !strings.Contains(err.Error(), "SCHEDULED_MESSAGES_INTERVAL") {
		t.Errorf("a bad interval: %v", err)
	}
}
