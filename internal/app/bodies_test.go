// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
)

// sniffLen is what the upload handler peeks at before it queues for a
// slot.
const sniffLen = 512

// bodies is what the handler reads of each upload, by its name, and holds
// that keep its reads waiting once it has sniffed it. It sits inside
// rho-kit's stack, between the transfer budget and the handler, so the
// tests wait on events instead of time: a held read is the handler busy,
// not waiting on the client, and arms no deadline.
type bodies struct {
	mu      sync.Mutex
	changed chan struct{} // closed and replaced on every change
	read    map[string]int64
	holds   map[string]chan struct{}
	held    map[string]bool
	ended   map[string]bool
}

func newBodies(t *testing.T) *bodies {
	b := &bodies{changed: make(chan struct{}), read: map[string]int64{}, holds: map[string]chan struct{}{}, held: map[string]bool{}, ended: map[string]bool{}}
	// A failed test must not leave a handler held.
	t.Cleanup(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for name, hold := range b.holds {
			close(hold)
			delete(b.holds, name)
		}
	})
	return b
}

// wrap observes the body of every request with a name parameter, and
// when its handler ends.
func (b *bodies) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		if name == "" || r.Body == nil {
			next.ServeHTTP(w, r)
			return
		}
		r.Body = &observedBody{ReadCloser: r.Body, bodies: b, name: name}
		defer b.update(func() { b.ended[name] = true })
		next.ServeHTTP(w, r)
	})
}

// hold keeps the handler's reads of name waiting once it has sniffed it,
// until release.
func (b *bodies) hold(name string) (release func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	hold := make(chan struct{})
	b.holds[name] = hold
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.holds[name] == hold {
			close(hold)
			delete(b.holds, name)
		}
	}
}

// update changes the state under the lock and wakes every waiter.
func (b *bodies) update(change func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change()
	close(b.changed)
	b.changed = make(chan struct{})
}

// until waits for done to hold, or reports false once ctx ends.
func (b *bodies) until(ctx context.Context, done func() bool) bool {
	for {
		b.mu.Lock()
		ok, changed := done(), b.changed
		b.mu.Unlock()
		if ok {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-changed:
		}
	}
}

// readAtLeast waits until the handler has read n bytes of name.
func (b *bodies) readAtLeast(ctx context.Context, name string, n int64) bool {
	return b.until(ctx, func() bool { return b.read[name] >= n })
}

// waitEnded waits until the handler of name has returned, whatever the
// client still sends or waits for.
func (b *bodies) waitEnded(ctx context.Context, t *testing.T, name string) {
	t.Helper()
	if !b.until(ctx, func() bool { return b.ended[name] }) {
		t.Fatalf("the handler of %s never returned", name)
	}
}

// waitHeld waits until a read of name waits on its hold: the upload
// holds its slot.
func (b *bodies) waitHeld(ctx context.Context, t *testing.T, name string) {
	t.Helper()
	if !b.until(ctx, func() bool { return b.held[name] }) {
		t.Fatalf("%s never took its slot", name)
	}
}

// observedBody counts what the handler reads and waits on a hold.
type observedBody struct {
	io.ReadCloser
	bodies *bodies
	name   string
}

func (o *observedBody) Read(p []byte) (int, error) {
	b := o.bodies
	b.mu.Lock()
	hold := b.holds[o.name]
	if b.read[o.name] < sniffLen {
		hold = nil
	}
	b.mu.Unlock()
	if hold != nil {
		b.update(func() { b.held[o.name] = true })
		<-hold
	}
	n, err := o.ReadCloser.Read(p)
	b.update(func() { b.read[o.name] += int64(n) })
	return n, err
}
