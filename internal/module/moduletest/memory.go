// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletest

import (
	"errors"
	"sync"
)

// ErrOutsideTx is a fake's answer to an event written outside a
// transaction, which the postgres stores refuse (rho-kit's outbox writer
// with RequireTx).
var ErrOutsideTx = errors.New("moduletest: an event outside a transaction")

// Memory is the state of a module's in-memory fake store. A transaction
// works on a copy and keeps it only when it succeeds; the one mutex makes
// transactions run one at a time.
type Memory[D any] struct {
	mu    *sync.Mutex
	data  *D
	inTx  bool
	clone func(D) D
}

// NewMemory returns the state d, copied for a transaction by clone.
func NewMemory[D any](d D, clone func(D) D) *Memory[D] {
	return &Memory[D]{mu: &sync.Mutex{}, data: &d, clone: clone}
}

// Lock locks the state outside a transaction, which holds the lock
// already; defer the function it returns.
func (m *Memory[D]) Lock() func() {
	if m.inTx {
		return func() {}
	}
	m.mu.Lock()
	return m.mu.Unlock
}

// InTx reports whether m is a transaction's copy: a fake's Emit fails
// outside one, as the outbox writes only in the change's transaction.
func (m *Memory[D]) InTx() bool { return m.inTx }

// Data is the state; read and change it under Lock.
func (m *Memory[D]) Data() *D { return m.data }

// Tx runs fn on a copy of the state and keeps the copy when fn succeeds.
func (m *Memory[D]) Tx(fn func(*Memory[D]) error) error {
	defer m.Lock()()
	work := m.clone(*m.data)
	if err := fn(&Memory[D]{mu: m.mu, data: &work, inTx: true, clone: m.clone}); err != nil {
		return err
	}
	*m.data = work
	return nil
}
