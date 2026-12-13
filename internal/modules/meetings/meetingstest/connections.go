// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"context"
	"slices"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// Connections are the people's connections as the connectors module
// keeps them (meetings.Connections), in memory: each with the access
// token it answers, or refused.
type Connections struct {
	mu      sync.Mutex
	list    []meetings.Connection
	tokens  map[uuid.UUID]string
	refused map[uuid.UUID]bool
}

// NewConnections returns none.
func NewConnections() *Connections {
	return &Connections{tokens: map[uuid.UUID]string{}, refused: map[uuid.UUID]bool{}}
}

// Connect adds c (its ID made when zero), answering access as its token,
// and returns it; it replaces the person's connection to the same
// account, as connecting it again does.
func (f *Connections) Connect(c meetings.Connection, access string) meetings.Connection {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = slices.DeleteFunc(f.list, func(o meetings.Connection) bool {
		return o.UserID == c.UserID && o.Tool == c.Tool && o.Account == c.Account
	})
	if c.ID == (uuid.UUID{}) {
		c.ID = uuid.NewV7()
	}
	f.list = append(f.list, c)
	f.tokens[c.ID] = access
	return c
}

// Disconnect removes c, as its person did under Settings → Connectors.
func (f *Connections) Disconnect(c meetings.Connection) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = slices.DeleteFunc(f.list, func(o meetings.Connection) bool { return o.ID == c.ID })
}

// Refuse makes the tool refuse c's token from now.
func (f *Connections) Refuse(c meetings.Connection) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refused[c.ID] = true
}

// Of implements meetings.Connections.
func (f *Connections) Of(_ context.Context, person uuid.UUID, tool meetings.Tool) ([]meetings.Connection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []meetings.Connection
	for _, c := range f.list {
		if c.UserID == person && c.Tool == tool {
			out = append(out, c)
		}
	}
	return out, nil
}

// Token implements meetings.Connections.
func (f *Connections) Token(_ context.Context, c meetings.Connection) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	token, ok := f.tokens[c.ID]
	if !ok || f.refused[c.ID] {
		return "", meetings.ErrGrantRefused
	}
	return token, nil
}

var _ meetings.Connections = (*Connections)(nil)

// CallApps are the call providers whose installation app the connectors
// module keeps, in memory (meetings.CallApps).
type CallApps map[meetings.Tool]bool

// HasApp implements meetings.CallApps.
func (a CallApps) HasApp(_ context.Context, tool meetings.Tool) (bool, error) { return a[tool], nil }
