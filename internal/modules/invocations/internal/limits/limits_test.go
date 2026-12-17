// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
)

// counter allows n actions per key.
type counter struct {
	n    int
	seen map[string]int
}

func (c *counter) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	if c.seen == nil {
		c.seen = map[string]int{}
	}
	c.seen[key]++
	return c.seen[key] <= c.n, time.Minute, nil
}

// Past either cap an invocation is refused, for each asker and each
// conversation on its own.
func TestTheCapsHoldPerAskerAndPerChannel(t *testing.T) {
	ctx := t.Context()
	asker, other, agent, channel, elsewhere := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	caps := limits.Caps{PerAsker: &counter{n: 2}, PerChannel: &counter{n: 3}}
	for range 2 {
		_, err := caps.Allow(ctx, "mention", asker, agent, channel)
		if err != nil {
			t.Fatal(err)
		}
	}
	retry, err := caps.Allow(ctx, "mention", asker, agent, elsewhere)
	if !errors.Is(err, limits.ErrCapped) || retry != time.Minute {
		t.Errorf("the asker's third: %v, %v", retry, err)
	}
	_, err = caps.Allow(ctx, "mention", other, agent, channel)
	if err != nil {
		t.Errorf("another asker's first: %v", err)
	}
	_, err = caps.Allow(ctx, "eventRule", uuid.NewV7(), agent, channel)
	if !errors.Is(err, limits.ErrCapped) {
		t.Errorf("the channel's fourth: %v", err)
	}
}

// A conversation at its cap takes nothing of the asker's: the channel is
// checked first, so the asker can still ask elsewhere.
func TestACappedChannelSparesTheAsker(t *testing.T) {
	ctx := t.Context()
	asker, channel, elsewhere := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	caps := limits.Caps{PerAsker: &counter{n: 1}, PerChannel: &counter{n: 0}}
	_, err := caps.Allow(ctx, "mention", asker, uuid.NewV7(), channel)
	if !errors.Is(err, limits.ErrCapped) {
		t.Fatalf("the capped channel: %v", err)
	}
	caps.PerChannel = &counter{n: 1}
	_, err = caps.Allow(ctx, "mention", asker, uuid.NewV7(), elsewhere)
	if err != nil {
		t.Errorf("the asker elsewhere: %v", err)
	}
}

// A wake no person asked counts against its agent, not against one key
// all such wakes share.
func TestAWakeWithoutAPersonCountsForItsAgent(t *testing.T) {
	ctx := t.Context()
	one, two := uuid.NewV7(), uuid.NewV7()
	caps := limits.Caps{PerAsker: &counter{n: 1}, PerChannel: &counter{n: 9}}
	for _, agent := range []uuid.UUID{one, two} {
		_, err := caps.Allow(ctx, "eventRule", uuid.UUID{}, agent, uuid.NewV7())
		if err != nil {
			t.Errorf("the first wake of %v: %v", agent, err)
		}
	}
	_, err := caps.Allow(ctx, "eventRule", uuid.UUID{}, one, uuid.NewV7())
	if !errors.Is(err, limits.ErrCapped) {
		t.Errorf("the second wake of one agent: %v", err)
	}
}

// Deliveries to a member and an integration's firings are never capped;
// every other trigger is.
func TestMembershipAndIntegrationsAreNeverCapped(t *testing.T) {
	caps := limits.Caps{PerAsker: &counter{}, PerChannel: &counter{}}
	for _, trigger := range []string{"membership", "outgoingWebhook", "command"} {
		_, err := caps.Allow(t.Context(), trigger, uuid.NewV7(), uuid.NewV7(), uuid.NewV7())
		if err != nil || limits.Capped(trigger) {
			t.Errorf("%s: %v", trigger, err)
		}
	}
	for _, trigger := range []string{"mention", "direct", "observe", "eventRule", "workflow"} {
		_, err := caps.Allow(t.Context(), trigger, uuid.NewV7(), uuid.NewV7(), uuid.NewV7())
		if !errors.Is(err, limits.ErrCapped) {
			t.Errorf("%s: %v", trigger, err)
		}
	}
}

// broken fails, even saying yes.
type broken struct{}

func (broken) Allow(context.Context, string) (bool, time.Duration, error) {
	return true, 0, errors.New("redis down")
}

// A limiter that cannot count refuses, never lets through.
func TestALimiterErrorRefuses(t *testing.T) {
	_, err := limits.Caps{PerAsker: &counter{n: 9}, PerChannel: broken{}}.Allow(t.Context(), "mention", uuid.NewV7(), uuid.NewV7(), uuid.NewV7())
	if err == nil {
		t.Error("allowed")
	}
}

// The caps default to 30 per asker and 60 per channel an hour, and the
// settings change them.
func TestTheCapsAreSettings(t *testing.T) {
	got := limits.Declared(&module.Env{})
	if len(got) != 2 || got[0].Count != 30 || got[1].Count != 60 || got[0].Window != time.Hour || got[1].Window != time.Hour {
		t.Errorf("defaults %+v", got)
	}
	t.Setenv(limits.PerAskerSetting, "5")
	t.Setenv(limits.PerChannelSetting, "7")
	env := &module.Env{}
	got = limits.Declared(env)
	if env.Err() != nil || got[0].Count != 5 || got[1].Count != 7 {
		t.Errorf("set %+v, %v", got, env.Err())
	}
	t.Setenv(limits.PerChannelSetting, "0")
	env = &module.Env{}
	limits.Declared(env)
	if env.Err() == nil {
		t.Error("a cap of 0 is accepted")
	}
}
