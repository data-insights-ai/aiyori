// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"fmt"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// hears are the core's events that end read handles (docs/explanation/agents.md, "The read
// handle"), each with the ids it is scoped by; one without them fails, so
// its job is tried again rather than ending nothing quietly.
func hears(svc *invocations.Service) map[module.CoreEvent]module.Hear {
	user := func(fn func(ctx context.Context, ids module.EventIDs) error, event string, channel bool) module.Hear {
		return func(ctx context.Context, payload []byte) error {
			ids, err := module.ParseEventIDs(payload)
			switch {
			case err != nil:
				return err
			case ids.UserID == uuid.UUID{}, channel && ids.ChannelID == uuid.UUID{}:
				return fmt.Errorf("invocations: %s without its ids", event)
			}
			return fn(ctx, ids)
		}
	}
	message := func(deleted bool, event string) module.Hear {
		return func(ctx context.Context, payload []byte) error {
			ids, err := module.ParseEventIDs(payload)
			switch {
			case err != nil:
				return err
			case ids.MessageID == uuid.UUID{}:
				return fmt.Errorf("invocations: %s without its message", event)
			}
			return svc.MessageChanged(ctx, ids.MessageID, deleted)
		}
	}
	return map[module.CoreEvent]module.Hear{
		module.CoreEvent(identity.AccountDisabled): user(func(ctx context.Context, ids module.EventIDs) error {
			return svc.AccountDisabled(ctx, ids.UserID)
		}, string(identity.AccountDisabled), false),
		module.CoreEvent(identity.APIKeysChanged): user(func(ctx context.Context, ids module.EventIDs) error {
			return svc.KeysChanged(ctx, ids.UserID)
		}, string(identity.APIKeysChanged), false),
		module.CoreEvent(chat.MemberRemoved): user(func(ctx context.Context, ids module.EventIDs) error {
			return svc.MemberLeft(ctx, ids.ChannelID, ids.UserID)
		}, string(chat.MemberRemoved), true),
		module.CoreEvent(chat.MessageEdited):  message(false, string(chat.MessageEdited)),
		module.CoreEvent(chat.MessageDeleted): message(true, string(chat.MessageDeleted)),
	}
}

// integrationsOff ends every external agent's handles and closes their
// calls as soon as integrations is switched off, at each change of the
// switches, so a call does not wait for the sweep's next round (docs/explanation/agents.md,
// "Ownership"). A core without switches has every module on.
func integrationsOff(core module.Core, svc *invocations.Service) func(context.Context) error {
	return func(ctx context.Context) error {
		if core.Switches == nil {
			return nil
		}
		for {
			changed := core.Switches.Changed()
			if !core.On(integrationsName) {
				if _, err := svc.End(ctx, invocations.HandleEvent{Reason: invocations.EndIntegrationsOff}); err != nil && ctx.Err() == nil {
					// The sweep's next round ends them too.
					core.Logger.LogAttrs(ctx, slog.LevelError, "end the handles of integrations switched off", slog.Any("error", err))
				}
			}
			select {
			case <-ctx.Done():
				return nil
			case <-changed:
			}
		}
	}
}
