// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package limits caps how often agents are invoked (docs/explanation/agents.md, "Cost"):
// Aiyori does not see what an external agent spends, so every runtime is
// capped per asker and per conversation, but deliveries to a member and an
// integration's firings, which behave as before.
package limits

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// The settings, their defaults and the core's keyed limiters they size.
const (
	PerAskerSetting   = "AGENT_INVOCATIONS_PER_ASKER_PER_HOUR"
	PerChannelSetting = "AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR"
	PerAskerDefault   = 30
	PerChannelDefault = 60
	PerAskerLimiter   = "agent-invocations-per-asker"
	PerChannelLimiter = "agent-invocations-per-channel"
)

// ErrCapped refuses an invocation past a cap.
var ErrCapped = errors.New("invocations: too many agent invocations this hour")

// Sizes are the caps per hour as the operator set them, which the admins
// read beside the workspace's switch.
type Sizes struct {
	PerAsker, PerChannel int
}

// SizesOf reads the settings, or their defaults.
func SizesOf(env *module.Env) Sizes {
	return Sizes{
		PerAsker:   env.PositiveInt(PerAskerSetting, PerAskerDefault),
		PerChannel: env.PositiveInt(PerChannelSetting, PerChannelDefault),
	}
}

// Declared are the module's keyed limiters (module.Module.Limits), sized
// by the settings env reads. The work role counts them too (Work): a wake
// of an agent that is no member, which only it opens, counts as a
// message's does.
func Declared(env *module.Env) []module.Limit {
	s := SizesOf(env)
	return []module.Limit{
		{Name: PerAskerLimiter, Count: s.PerAsker, Window: time.Hour, Work: true},
		{Name: PerChannelLimiter, Count: s.PerChannel, Window: time.Hour, Work: true},
	}
}

// uncapped are the triggers that behave as before and are not counted: a
// delivery to an agent that is a member (membership), an outgoing
// webhook's firing and a slash command.
var uncapped = []string{"membership", "outgoingWebhook", "command"}

// Capped reports whether an invocation by trigger counts against the caps.
func Capped(trigger string) bool { return !slices.Contains(uncapped, trigger) }

// Limiter is the core's keyed limiter (module.Limiter).
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// Caps are the two limiters; a nil one, of a core without limiters (a
// test's), caps nothing.
type Caps struct {
	PerAsker, PerChannel Limiter
}

// Allow counts an invocation by trigger of asker in channel, or refuses
// it with ErrCapped and how long to wait. The channel is counted first,
// so a conversation at its cap takes no token of the asker's. A wake no
// person asked (asker the nil id) counts against its agent, so such
// wakes of different agents do not share one key.
//
// A token is taken even when the transaction that asked rolls back
// afterwards: the limiters live outside the database. That errs on the
// side of refusing, which is the cap's purpose, so it stays.
func (c Caps) Allow(ctx context.Context, trigger string, asker, agent, channel uuid.UUID) (time.Duration, error) {
	if !Capped(trigger) {
		return 0, nil
	}
	if asker == (uuid.UUID{}) {
		asker = agent
	}
	for _, step := range []struct {
		limiter Limiter
		key     uuid.UUID
	}{{c.PerChannel, channel}, {c.PerAsker, asker}} {
		if step.limiter == nil {
			continue
		}
		ok, retry, err := step.limiter.Allow(ctx, step.key.String())
		if err != nil {
			return 0, err
		}
		if !ok {
			return retry, ErrCapped
		}
	}
	return 0, nil
}
