// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"bytes"
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"
)

// Fetcher serves Files by URL; any other URL is refused like a private
// address.
type Fetcher map[string]string

// Fetch implements integrations.Fetcher.
func (f Fetcher) Fetch(_ context.Context, url string) (egress.File, error) {
	content, ok := f[url]
	if !ok {
		return egress.File{}, egress.ErrBlocked
	}
	return egress.File{Name: "file.txt", ContentType: "text/plain; charset=utf-8", Body: io.NopCloser(strings.NewReader(content))}, nil
}

// Hosts is the workspace's list of internal hosts, by "host:port" as
// net.JoinHostPort writes it; identity keeps the real one.
type Hosts map[string]bool

// HostAllowed implements integrations.Hosts.
func (h Hosts) HostAllowed(_ context.Context, host string, port int) (bool, error) {
	return h[net.JoinHostPort(host, strconv.Itoa(port))], nil
}

// Creators are the people's roles over the accounts chat knows: identity
// answers the real webhooks.Creators.
type Creators struct {
	Accounts chattest.Accounts
	Roles    map[uuid.UUID]identity.Role
}

// RolesOf implements webhooks.Creators: the roles of the enabled accounts.
func (c Creators) RolesOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Role, error) {
	out := map[uuid.UUID]identity.Role{}
	for _, id := range ids {
		if c.Accounts[id] {
			out[id] = c.Roles[id]
		}
	}
	return out, nil
}

// NewSealer seals bearer tokens as the module does, with rho-kit's
// envelope.Box, under a fixed test key.
func NewSealer() integrations.Sealer {
	kek, err := kekstatic.NewKEK("test", bytes.Repeat([]byte{9}, 32))
	if err != nil {
		panic(err) // a fixed 32-byte key always builds
	}
	return envelope.NewBox(kek, "integrations-test")
}
