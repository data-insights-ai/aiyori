// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// revokeTimeout bounds all revocations of one change together: the
// connections are gone by then either way.
const revokeTimeout = 10 * time.Second

// revocation is a connection to revoke the tokens of: a built-in
// connector's with its token, which the api opens; a remote server's
// (remote) without, as only the work role opens its tokens.
type revocation struct {
	conn   Connection
	token  string
	remote bool
}

// revocations are the revocations (RFC 7009) of conns, read before the
// connections and their servers are deleted: a built-in connector's
// refresh token, which revokes its access token with it at most servers,
// else the access token; a remote server's connection as it is. A
// connection whose authorization server names no revocation endpoint, or
// a built-in connector's whose tokens do not open, is left out.
func (s *Service) revocations(ctx context.Context, conns ...Connection) []revocation {
	var out []revocation
	for _, c := range conns {
		if c.RevocationEndpoint == "" {
			continue
		}
		srv, err := s.store.Server(ctx, c.ServerID)
		if err != nil {
			continue
		}
		if srv.Kind != KindBuiltin {
			out = append(out, revocation{conn: c, remote: true})
			continue
		}
		if s.builtinTokens.sealer == nil {
			continue
		}
		if tokens, err := open(ctx, s.builtinTokens, c); err == nil {
			out = append(out, revocation{conn: c, token: revokingToken(tokens)})
		}
	}
	return out
}

// revokingToken is the token that revokes a grant: the refresh token, else the
// access token.
func revokingToken(t Tokens) string {
	if t.Refresh != "" {
		return t.Refresh
	}
	return t.Access
}

// revoke revokes the tokens of connections already deleted, best effort:
// a built-in connector's at once, all under one deadline, detached from
// the caller's request, so an authorization server that hangs or refuses
// delays the answer by at most the deadline and keeps nothing; a remote
// server's through the work role (Queue.EnqueueRevoke). A grant another
// connection still holds (the same account and app, of another person or
// the same one again) is left alone: revoking it at Google would end that
// connection too; so is one whose check fails.
func (s *Service) revoke(ctx context.Context, list []revocation) {
	list = slices.DeleteFunc(list, func(r revocation) bool {
		held, err := s.store.GrantHeld(ctx, r.conn)
		return held || err != nil
	})
	list = slices.DeleteFunc(list, func(r revocation) bool {
		if !r.remote {
			return false
		}
		if err := s.queue.EnqueueRevoke(ctx, r.conn); err != nil {
			s.log.WarnContext(ctx, "connectors: enqueue a revocation", slog.String("connection", r.conn.ID.String()), slog.Any("error", err))
		}
		return true
	})
	if len(list) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.revokeTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, r := range list {
		wg.Go(func() {
			_ = s.remote.Revoke(ctx, r.conn, r.token) // best effort, see above
		})
	}
	wg.Wait()
}

// Revoke revokes the tokens of c, a remote server's connection the api
// deleted or replaced (RFC 7009): the work role opens them, which the api
// cannot. Tokens a connection still keeps, or a grant another connection
// holds, are left alone, as the api checked when it queued them: the
// api writes the job, and a revocation would end a live connection.
func (r *Runtime) Revoke(ctx context.Context, c Connection) error {
	stored, err := r.store.Connection(ctx, c.ID)
	switch {
	case err == nil && bytes.Equal(stored.Sealed, c.Sealed):
		return nil
	case err != nil && !errors.Is(err, ErrNotFound):
		return err
	}
	if held, err := r.store.GrantHeld(ctx, c); err != nil || held {
		return err
	}
	tokens, err := open(ctx, r.sealer, c)
	if err != nil {
		return err
	}
	return r.remote.Revoke(ctx, c, revokingToken(tokens))
}

// BindSeals binds the tokens a migration listed as sealed before their
// endpoints were part of the binding (remoteBinding), and takes each off
// the list. The work role runs it from its start until the list is
// empty. Only a listed token opens with the old binding, and only while
// its row still names the endpoints the migration found, while the api
// was stopped: a row the api changed since is taken off unbound, so its
// token never opens, and its connection must connect again, as must one
// whose token does not open.
func (r *Runtime) BindSeals(ctx context.Context) error {
	listed, err := r.store.UnboundSeals(ctx)
	if err != nil {
		return err
	}
	unbound := tokenBox{sealer: r.sealer.sealer, bind: binding}
	for _, was := range listed {
		_, err := r.store.RefreshConnection(ctx, was.ID, r.now(), func(cur Connection) (*Connection, error) {
			if !slices.Equal(endpoints(cur), endpoints(was)) {
				return nil, nil
			}
			tokens, err := open(ctx, unbound, cur)
			if err != nil {
				return nil, nil //nolint:nilerr // an unopenable token stays; its connection connects again
			}
			return sealed(ctx, r.sealer, cur, tokens)
		})
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := r.store.DropUnboundSeal(ctx, was.ID); err != nil {
			return err
		}
	}
	return nil
}
