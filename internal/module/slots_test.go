// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/module"
)

func working(name string, w module.Work, err error) module.Module {
	return module.Module{Name: name, Work: func(*module.Env) module.WorkBuild {
		return func(module.Core) (module.Work, error) { return w, err }
	}}
}

// The work role builds the modules that work, each with what it registers
// and the client it enqueues on, by its name, or with its ports or texts alone; a
// module with one of Register and Use, or with nothing, stops it.
func TestTheWorkRoleBuildsTheModulesThatWork(t *testing.T) {
	work := module.Work{Register: func(*periodic.Registry) {}, Use: func(*river.Client[pgx.Tx]) {}}
	got, err := module.BuildWork([]module.Module{{Name: "idle"}, working("busy", work, nil)}, &module.Env{}, module.Core{})
	if err != nil || len(got) != 1 || got[0].Name != "busy" {
		t.Fatalf("works %d, %v", len(got), err)
	}
	_, err = module.BuildWork([]module.Module{working("half", module.Work{Use: work.Use}, nil)}, &module.Env{}, module.Core{})
	if err == nil || !strings.Contains(err.Error(), "half") {
		t.Errorf("a work without Register: %v", err)
	}
	ports := module.Work{Ports: module.Ports{EmojiNames: noEmoji{}}}
	if got, err := module.BuildWork([]module.Module{working("ported", ports, nil)}, &module.Env{}, module.Core{}); err != nil || len(got) != 1 {
		t.Errorf("a work of ports alone: %d, %v", len(got), err)
	}
	texts := module.Work{Texts: noTexts{}}
	if got, err := module.BuildWork([]module.Module{working("searched", texts, nil)}, &module.Env{}, module.Core{}); err != nil || len(got) != 1 || got[0].Texts == nil {
		t.Errorf("a work of texts alone: %d, %v", len(got), err)
	}
	_, err = module.BuildWork([]module.Module{working("empty", module.Work{}, nil)}, &module.Env{}, module.Core{})
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("a work of nothing: %v", err)
	}
}

// Every runs a step at once and then on each tick, until its context ends.
func TestEveryRunsAtOnceAndOnEachTick(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	steps := 0
	if err := module.Every(ctx, time.Nanosecond, func(context.Context) {
		if steps++; steps == 3 {
			stop()
		}
	}); err != nil || steps != 3 {
		t.Errorf("%d steps, %v", steps, err)
	}
}

// A round runs until its context ends, through a failure, and logs it.
func TestARoundGoesOnAfterAFailure(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	var logged strings.Builder
	rounds := 0
	round := module.Round(slog.New(slog.NewTextHandler(&logged, nil)), "test round", time.Nanosecond, func(context.Context) (int, error) {
		if rounds++; rounds == 2 {
			stop()
		}
		return 1, errors.New("refused")
	})
	if err := round(ctx); err != nil || rounds != 2 || !strings.Contains(logged.String(), "refused") {
		t.Errorf("%d rounds, %v, logged %q", rounds, err, logged.String())
	}
}

// List leaves out empty items and trims the rest.
func TestListTrimsAndDropsEmptyItems(t *testing.T) {
	if got := module.List(" a, ,b ,"); strings.Join(got, "|") != "a|b" {
		t.Errorf("list %q", got)
	}
}

// noEmoji is reactions.EmojiNames that knows none.
type noEmoji struct{}

func (noEmoji) Has(context.Context, string) (bool, error) { return false, nil }

// A module's work that needs another's is built after it and gets the
// offer of that work; a work of an offer alone is a work.
func TestTheWorkRoleBuildsWhatAWorkNeedsFirst(t *testing.T) {
	var got any
	caller := module.Module{Name: "caller", Needs: []string{"callee"}, Work: func(*module.Env) module.WorkBuild {
		return func(c module.Core) (module.Work, error) {
			got = c.Needed["callee"]
			return module.Work{Offers: "used"}, nil
		}
	}}
	b, err := module.BuildWork([]module.Module{caller, working("callee", module.Work{Offers: "service"}, nil)}, &module.Env{}, module.Core{})
	if err != nil || got != "service" || len(b) != 2 || b[0].Name != "caller" {
		t.Errorf("needed %v, built %d, %v", got, len(b), err)
	}
}

// A work that needs a module without work is built, with a nil offer for
// it: its wire decides whether it can do without.
func TestAWorkThatNeedsAModuleWithoutWorkGetsNoOffer(t *testing.T) {
	got := any("unset")
	caller := module.Module{Name: "caller", Needs: []string{"idle"}, Work: func(*module.Env) module.WorkBuild {
		return func(c module.Core) (module.Work, error) {
			got = c.Needed["idle"]
			return module.Work{Offers: "used"}, nil
		}
	}}
	b, err := module.BuildWork([]module.Module{caller, {Name: "idle"}}, &module.Env{}, module.Core{})
	if err != nil || got != nil || len(b) != 1 {
		t.Errorf("needed %v, built %d, %v", got, len(b), err)
	}
}

// noTexts is a source of texts for chat's search that nothing asks.
type noTexts struct{ search.Texts }
