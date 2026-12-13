// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	"github.com/bds421/rho-kit/security/v2/jwtutil"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// budgets is a limiter of n subscribes per credential, recording what
// asked it.
type budgets struct {
	left  map[string]int
	n     int
	asked []string
}

func (b *budgets) take(_ context.Context, credential string) error {
	b.asked = append(b.asked, credential)
	if _, ok := b.left[credential]; !ok {
		b.left[credential] = b.n
	}
	if b.left[credential] == 0 {
		return errOverBudget
	}
	b.left[credential]--
	return nil
}

// Each subscribe draws on its credential's allowance before anything is
// checked: past it the subscribe is refused and the connection ends, so
// one connection cannot drive the checks without end. A key that spent
// its allowance leaves the account's browser session subscribing.
func TestAKeyPastItsAllowanceLeavesTheSessionSubscribing(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	me := uuid.NewV7()
	key := identity.Principal{UserID: me, KeyID: uuid.NewV7()}
	session := identity.Principal{UserID: me, SessionID: uuid.NewV7()}
	checks := 0
	var ended []string
	limit := &budgets{left: map[string]int{}, n: 2}
	rule := allowAll()
	rule.active = func(context.Context, []uuid.UUID) error { checks++; return nil }
	rule.budget = limit.take
	rule.overrun = func(user, client string) { ended = append(ended, user+"/"+client) }
	subscribe := func(p identity.Principal, client string) bool {
		reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(p))
		if err != nil {
			t.Fatal(err)
		}
		return rule.subscribeRule(reply.Context, kitcentrifuge.ChannelAuthEvent{UserID: me.String(), ClientID: client, Channel: chat.UserTopic(me)}) == nil
	}
	var byKey []bool
	for range 3 {
		byKey = append(byKey, subscribe(key, "k"))
	}
	if !slices.Equal(byKey, []bool{true, true, false}) || checks != 2 {
		t.Errorf("key allowed %v after %d checks, want [true true false] after 2", byKey, checks)
	}
	if !slices.Equal(ended, []string{me.String() + "/k"}) {
		t.Errorf("ended %v, want the key's connection", ended)
	}
	if !subscribe(session, "s") {
		t.Error("the session was refused after the key spent its allowance")
	}
}

// A key limited to channels is refused a topic out of its reach before it
// draws on its allowance.
func TestAKeysSubscribesOutOfItsReachCostNoAllowance(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	me, allowed := uuid.NewV7(), uuid.NewV7()
	limit := &budgets{left: map[string]int{}, n: 100}
	rule := allowAll()
	rule.budget = limit.take
	claims := claimsOf(identity.Principal{UserID: me, KeyID: uuid.NewV7(), Channels: []uuid.UUID{allowed}})
	reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claims)
	if err != nil {
		t.Fatal(err)
	}
	subscribe := func(topic string) error {
		return rule.subscribeRule(reply.Context, kitcentrifuge.ChannelAuthEvent{UserID: me.String(), Channel: topic})
	}
	for _, topic := range []string{chat.ChannelTopic(uuid.NewV7()), chat.UserTopic(me), chat.PublicChannels, "channel:x"} {
		if subscribe(topic) == nil {
			t.Errorf("%s allowed", topic)
		}
	}
	if len(limit.asked) != 0 {
		t.Errorf("out of reach drew on the allowance %d times", len(limit.asked))
	}
	err = subscribe(chat.ChannelTopic(allowed))
	if err != nil || len(limit.asked) != 1 {
		t.Errorf("its own channel: asked %d times", len(limit.asked))
	}
}

// A credential holds at most MaxConnections on a replica, also when its
// connects come at once; the account's other credentials still connect,
// a refused connect and a disconnect give the slot back, and sweep frees
// one whose connection the node never held.
func TestACredentialHoldsAtMostMaxConnectionsOnAReplica(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	me := uuid.NewV7()
	key := claimsOf(identity.Principal{UserID: me, KeyID: uuid.NewV7()})
	rule := allowAll()
	rule.slots = newSlots()
	connect := func(claims jwtutil.Claims, client string) bool {
		_, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{ClientID: client}, claims)
		return err == nil
	}
	// Which connects win the race is up to the scheduler, so the steps below
	// give back slots of clients known to hold one.
	var mu sync.Mutex
	var held []string
	var wg sync.WaitGroup
	for i := range 3 * MaxConnections {
		wg.Go(func() {
			if client := fmt.Sprint("k", i); connect(key, client) {
				mu.Lock()
				held = append(held, client)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if n := len(held); n != MaxConnections {
		t.Fatalf("%d of the key's connects at once passed, want %d", n, MaxConnections)
	}
	if !connect(claimsOf(identity.Principal{UserID: me, SessionID: uuid.NewV7()}), "s") {
		t.Error("the session was refused while the key held its connections")
	}
	credential := "key:" + bindingMust(t, key).key.String()
	rule.slots.release(credential, held[0])
	if !connect(key, "again") || connect(key, "over") {
		t.Error("a disconnect did not give exactly one slot back")
	}
	rule.slots.sweep(func(_, client string) bool { return client != held[1] }, time.Now().Add(time.Hour))
	if !connect(key, "swept") {
		t.Error("sweep did not free the slot of a connection the node never held")
	}
	refusing := pastItsEnd(me)
	refusing.slots = newSlots()
	for i := range MaxConnections + 1 {
		if _, err := refusing.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{ClientID: fmt.Sprint(i)}, key); err == nil {
			t.Fatal("a refused account connected")
		}
	}
	if len(refusing.slots.held) != 0 {
		t.Error("a refused connect kept its slot")
	}
}

func bindingMust(t *testing.T, claims jwtutil.Claims) binding {
	t.Helper()
	b, err := bindingOf(claims)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
