// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package googletest is the google module's fakes: the people's Google
// connections as the connectors module keeps them, a person's calendars
// and Drive in memory, the kinds of accounts, and the module's own
// requests to Google on a test's client (API).
package googletest

import (
	"context"
	"slices"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Connections are the people's connections as the connectors module
// keeps them (google.Connections), in memory: each with the access token
// it answers, or refused.
type Connections struct {
	mu      sync.Mutex
	list    []google.Connection
	tokens  map[uuid.UUID]string
	refused map[uuid.UUID]bool
	// Renewed counts the rounds that renewed the grants.
	Renewed int
}

// NewConnections returns none.
func NewConnections() *Connections {
	return &Connections{tokens: map[uuid.UUID]string{}, refused: map[uuid.UUID]bool{}}
}

// Connect adds c (its ID made when zero), answering access as its token,
// and returns it; it replaces the person's connection to the same
// account, as connecting it again does.
func (f *Connections) Connect(c google.Connection, access string) google.Connection {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = slices.DeleteFunc(f.list, func(o google.Connection) bool { return o.UserID == c.UserID && o.Account == c.Account })
	if c.ID == (uuid.UUID{}) {
		c.ID = uuid.NewV7()
	}
	f.list = append(f.list, c)
	f.tokens[c.ID] = access
	return c
}

// Disconnect removes c, as its person did under Settings → Connectors.
func (f *Connections) Disconnect(c google.Connection) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = slices.DeleteFunc(f.list, func(o google.Connection) bool { return o.ID == c.ID })
}

// Refuse makes Google refuse c's token from now.
func (f *Connections) Refuse(c google.Connection) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refused[c.ID] = true
}

// Of implements google.Connections.
func (f *Connections) Of(_ context.Context, person uuid.UUID) ([]google.Connection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []google.Connection
	for _, c := range f.list {
		if c.UserID == person {
			out = append(out, c)
		}
	}
	return out, nil
}

// Token implements google.Connections.
func (f *Connections) Token(_ context.Context, c google.Connection) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	token, ok := f.tokens[c.ID]
	if !ok || f.refused[c.ID] {
		return "", google.ErrGrantRefused
	}
	return token, nil
}

// Renew implements google.Connections; Renewed counts the calls.
func (f *Connections) Renew(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Renewed++
	return nil
}

// Kinds names the accounts in it assistants and every other one a person
// (google.Kinds).
type Kinds map[uuid.UUID]bool

// Kinds implements google.Kinds.
func (k Kinds) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := make(map[uuid.UUID]identity.Kind, len(ids))
	for _, id := range ids {
		out[id] = identity.KindPerson
		if k[id] {
			out[id] = identity.KindAssistant
		}
	}
	return out, nil
}

var (
	_ google.Connections = (*Connections)(nil)
	_ google.Kinds       = Kinds{}
)
