// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package outbox_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"uuid"

	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"

	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"
)

// An entry on an unordered key goes out at once, on a key of its own;
// the entries of any other key keep their order on it.
func TestUnorderedKeysGoOutAtOnce(t *testing.T) {
	t.Parallel()
	entry := func(key string) rhooutbox.Entry {
		e, id := rhooutbox.Entry{RoutingKey: key}, uuid.NewV7()
		copy(e.ID[:], id[:])
		return e
	}
	key := outbox.PublishKey("admins")
	if first, second := entry("admins"), entry("admins"); key(first) == key(second) {
		t.Errorf("two unordered entries share the key %q", key(first))
	}
	if a, b := key(entry("channel:1")), key(entry("channel:1")); a != b || a != "channel:1" {
		t.Errorf("one key's entries go by %q and %q", a, b)
	}
}

// A change writes in its transaction only: outside one nothing is
// written, so nobody hears of a change that may not be there.
func TestAWriteNeedsTheChangesTransaction(t *testing.T) {
	t.Parallel()
	events, written := outboxtest.Writer(nil)
	if err := events.Write(t.Context(), outbox.Live("user:1", "x.changed", []byte(`{}`))); err == nil || len(written.All()) != 0 {
		t.Errorf("written outside a transaction: %v, %v", err, written.All())
	}
	if err := events.Write(outboxtest.InTx(t.Context()), outbox.Live("user:1", "x.changed", []byte(`{}`))); err != nil {
		t.Fatal(err)
	}
	got := written.All()
	if len(got) != 1 || got[0].Topic != outbox.Realtime || got[0].RoutingKey != "user:1" || got[0].MessageType != "x.changed" || got[0].MessageID == "" {
		t.Errorf("written %+v", got)
	}
}

// The writer has no way to write outside a transaction: Write, which
// needs one, and Notify, which writes through it, are its only methods.
func TestTheWriterWritesOnlyInATransaction(t *testing.T) {
	t.Parallel()
	var methods []string
	for m := range reflect.TypeFor[*outbox.Writer]().Methods() {
		methods = append(methods, m.Name)
	}
	// Notify writes through Write.
	if !slices.Equal(methods, []string{"Notify", "Write"}) {
		t.Errorf("the writer's methods %v, want only Notify and Write", methods)
	}
}

type request struct{ err error }

func (request) Key() string                { return "notify:person:1" }
func (request) Type() string               { return "notify.request" }
func (r request) Payload() ([]byte, error) { return []byte(`{}`), r.err }

// A request to notify goes on its topic by its key; one that cannot be
// encoded is no entry.
func TestANotificationGoesByItsKey(t *testing.T) {
	t.Parallel()
	e, err := outbox.Notification(request{})
	if err != nil || e.Topic != outbox.Notify || e.Key != "notify:person:1" || e.Type != "notify.request" {
		t.Errorf("entry %+v, %v", e, err)
	}
	broken := errors.New("broken")
	if _, err := outbox.Notification(request{err: broken}); !errors.Is(err, broken) {
		t.Errorf("err %v, want %v", err, broken)
	}
}
