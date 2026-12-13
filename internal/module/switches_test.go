// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"
	"github.com/bds421/rho-kit/security/v2/jwtutil"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// switchBoard is switches a test flips.
type switchBoard struct {
	mu      sync.Mutex
	off     map[string]bool
	changed chan struct{}
}

func newSwitchBoard() *switchBoard {
	return &switchBoard{off: map[string]bool{}, changed: make(chan struct{})}
}

func (s *switchBoard) On(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off[name]
}

func (s *switchBoard) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

func (s *switchBoard) set(name string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.off[name] = !on
	close(s.changed)
	s.changed = make(chan struct{})
}

// A module's background tasks start once and run through any number of
// switch-offs: a batch worker and a key provider, which refuse a second
// start, never end, and only the rounds wait (Open), while a cleanup and
// an always-on module's task stay open.
func TestAModulesBackgroundRoundsWaitWhileItIsOff(t *testing.T) {
	rounds := make(chan struct{}, 1)
	worker := batchworker.New("deliveries", time.Hour, module.Gated(func(context.Context) error {
		rounds <- struct{}{}
		return nil
	}))
	keys := jwtutil.NewProviderWithKeySet(keySet(t), jwtutil.WithAllowAnyIssuer(), jwtutil.WithAllowAnyAudience())
	list, seen := gifsAndHolds(worker, keys)
	board := newSwitchBoard()
	var tasks []func(context.Context) error
	core := module.Core{Switches: board, Background: func(_ string, task func(context.Context) error) { tasks = append(tasks, task) }}
	if _, err := module.BuildAll(list, &module.Env{}, core); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, len(tasks))
	for _, task := range tasks {
		go func() { ended <- task(ctx) }()
	}
	got := map[string]context.Context{}
	for name, c := range seen {
		got[name] = <-c
	}
	<-rounds // the worker's first round, at its start
	for _, on := range []bool{false, true, false, true} {
		board.set("gifs", on)
		board.set("holds", on)
		if module.Open(got["rounds"]) != on || !module.Open(got["cleanup"]) || !module.Open(got["holds"]) {
			t.Errorf("gifs %v: rounds %v, cleanup %v, holds %v", on,
				module.Open(got["rounds"]), module.Open(got["cleanup"]), module.Open(got["holds"]))
		}
		select {
		case err := <-ended:
			t.Fatalf("a task ended with gifs %v: %v", on, err)
		default:
		}
	}
	worker.Wake()
	<-rounds // on again, the same worker takes its next round
	cancel()
	for range tasks {
		if err := <-ended; err != nil {
			t.Errorf("a task failed at the end: %v", err)
		}
	}
}

// keySet is a key provider's keys: a public key made for the test.
func keySet(t *testing.T) *jwtutil.KeySet {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	set, err := jwtutil.ParseKeySet(fmt.Appendf(nil, `{"keys":[{"kty":"EC","crv":"P-256","kid":"test","alg":"ES256","use":"sig","x":%q,"y":%q}]}`,
		b64(pub[1:33]), b64(pub[33:])))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// gifsAndHolds are a module gifs with a batch worker, a key provider, a
// loop and a cleanup, and an always-on module holds with a loop; seen
// hands on each loop's context, by its name, once it starts.
func gifsAndHolds(worker *batchworker.Worker, keys *jwtutil.Provider) ([]module.Module, map[string]chan context.Context) {
	seen := map[string]chan context.Context{}
	watch := func(core module.Core, name string, wrap func(func(context.Context) error) func(context.Context) error) {
		c := make(chan context.Context, 1)
		seen[name] = c
		core.Background(name, wrap(func(ctx context.Context) error {
			c <- ctx
			<-ctx.Done()
			return nil
		}))
	}
	same := func(f func(context.Context) error) func(context.Context) error { return f }
	gifs := module.Module{Name: "gifs", Configure: func(*module.Env) module.Build {
		return func(core module.Core) (module.Provides, error) {
			core.Background("deliveries", worker.Start)
			core.Background("keys", keys.Run)
			watch(core, "rounds", same)
			watch(core, "cleanup", module.Cleanup)
			return module.Provides{Personal: module.Personal{None: "keeps nothing"}}, nil
		}
	}}
	holds := module.Module{Name: "holds", AlwaysOn: true, Configure: func(*module.Env) module.Build {
		return func(core module.Core) (module.Provides, error) {
			watch(core, "holds", same)
			return module.Provides{Personal: module.Personal{None: "keeps nothing"}}, nil
		}
	}}
	return []module.Module{gifs, holds}, seen
}
