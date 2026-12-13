// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package hosts is the workspace's list of internal hosts: the hosts and
// ports on private networks that the egress client lets sign-on, the
// integrations an admin created and a dictation server of one's own reach
// (docs/adr/0013-egress.md). Admins keep it; every change is audited. It
// is a part of identity's core on its Kernel, because sign-on needs it
// whichever modules are on.
package hosts

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Host is a host and port on a private network the egress client may
// reach, for the callers ADR 0013 lets use the list.
type Host struct {
	// Name is the host name or address, lower case, without a final dot
	// or IPv6 brackets; it is compared exactly, without wildcards.
	Name      string
	Port      int
	CreatedBy uuid.UUID
	CreatedAt time.Time
}

// Entry is the host and port as an admin writes them.
func (h Host) Entry() string { return net.JoinHostPort(h.Name, strconv.Itoa(h.Port)) }

// Lister reads the list. internal/identity/postgres implements it.
type Lister interface {
	// Host is the entry of name and port; identity.ErrNotFound without one.
	Host(ctx context.Context, name string, port int) (Host, error)
}

// Store is identity's store with the list of internal hosts.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	Lister
	// InsertHost adds an entry; one listed already stays as it is.
	InsertHost(ctx context.Context, h Host) error
	// Hosts lists the entries by name and port.
	Hosts(ctx context.Context) ([]Host, error)
	// DeleteHost removes an entry; identity.ErrNotFound without one.
	DeleteHost(ctx context.Context, name string, port int) error
}

// Service keeps the list of internal hosts.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New keeps the list on core's Kernel and store.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}

// Allow lets the egress client's callers ADR 0013 names reach host and
// port on private networks; only admins may. Metadata and link-local
// addresses stay refused whatever is listed.
func (s *Service) Allow(ctx context.Context, entry string) (Host, error) {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return Host{}, err
	}
	name, port, err := parseEntry(entry)
	if err != nil {
		return Host{}, err
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.InsertHost(ctx, Host{Name: name, Port: port, CreatedBy: p.UserID, CreatedAt: s.kernel.Now()}); err != nil {
			return fmt.Errorf("store the host: %w", err)
		}
		return identity.EmitToAdmins(ctx, tx, identity.HostsChanged)
	})
	if err != nil {
		return Host{}, err
	}
	h, err := s.store.Host(ctx, name, port)
	if err != nil {
		return Host{}, err
	}
	s.kernel.Record(ctx, p, audit.InternalHostAllowed, target(h), nil)
	return h, nil
}

// Remove takes an entry off the list; it holds for the next connection.
func (s *Service) Remove(ctx context.Context, entry string) error {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	name, port, err := parseEntry(entry)
	if err != nil {
		return err
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.DeleteHost(ctx, name, port); err != nil {
			return fmt.Errorf("remove the host: %w", err)
		}
		return identity.EmitToAdmins(ctx, tx, identity.HostsChanged)
	})
	if err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.InternalHostRemoved, target(Host{Name: name, Port: port}), nil)
	return nil
}

// List is the list, for admins.
func (s *Service) List(ctx context.Context) ([]Host, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.store.Hosts(ctx)
}

// Allowed answers the egress guard from store: whether host and port are
// listed. It checks no caller; the egress client asks for every
// connection of a caller ADR 0013 lets use the list, and the integrations
// module when an admin saves a URL. Built from the store alone, it
// serves the client that every part and module is built on.
func Allowed(store Lister) func(ctx context.Context, host string, port int) (bool, error) {
	return func(ctx context.Context, host string, port int) (bool, error) {
		name, ok := normalize(host)
		if !ok {
			return false, nil
		}
		_, err := store.Host(ctx, name, port)
		if errors.Is(err, identity.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
}

// HostAllowed is Allowed on the part's store.
func (s *Service) HostAllowed(ctx context.Context, host string, port int) (bool, error) {
	return Allowed(s.store)(ctx, host, port)
}

func target(h Host) string { return "internal-hosts/" + h.Entry() }

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.:-]{0,251}[a-z0-9])?$`)

// normalize lowercases a host name and drops a final dot and IPv6
// brackets.
func normalize(raw string) (string, bool) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	return host, hostName.MatchString(host)
}

// parseEntry reads an entry, "host:port" ("[::1]:8080" for an IPv6
// address): one receiver, not a whole host.
func parseEntry(raw string) (string, int, error) {
	bad := fmt.Errorf("%w: host: a host and port such as ci.internal:8443, without scheme or path", identity.ErrInvalidInput)
	h, p, err := net.SplitHostPort(strings.TrimSpace(raw))
	if err != nil {
		return "", 0, bad
	}
	host, ok := normalize(h)
	port, err := strconv.Atoi(p)
	if !ok || err != nil || port < 1 || port > 65535 {
		return "", 0, bad
	}
	return host, port, nil
}
