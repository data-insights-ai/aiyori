// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"crypto/rand"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/envelopes"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/notices"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/optins"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personaldata"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/revoke"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/stepcalls"
)

// Service is the module's facade over its parts, each on its own narrow
// port of the one Store; it holds no domain of its own.
type Service struct {
	p         Ports
	log       *calllog.Service
	handles   *handles.Service
	revoke    *revoke.Service[Store]
	rules     *rules.Service
	optins    *optins.Service
	notices   *notices.Service
	describer *runtime.Describer
	admission *admission.Service
	envelopes *envelopes.Service
	steps     *stepcalls.Service
	personal  *personaldata.Service
}

// NewService returns the service on p.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Random == nil {
		p.Random = rand.Reader
	}
	s := &Service{p: p}
	st := p.Store
	s.log = calllog.New(calllog.Ports{Store: st, Members: p.Members, Owned: s.owned})
	s.handles = handles.New(handles.Ports{
		Store: st, InTx: inTx(st, func(tx Store) handles.Store { return tx }), Random: p.Random, Now: p.Now,
	})
	s.revoke = revoke.New(revoke.Ports[Store]{InTx: st.InTx, Now: p.Now})
	s.rules = rules.New(rules.Ports{
		Store: st, InTx: inTx(st, func(tx Store) rules.Store { return tx }),
		Revoking: revoking(s.revoke, func(tx Store) rules.Store { return tx }),
		Channels: p.Channels, People: p.People, Accounts: p.Accounts, Members: p.Members, Lines: p.Lines, Now: p.Now,
	})
	s.optins = optins.New(optins.Ports{
		Store: st, InTx: inTx(st, func(tx Store) optins.Store { return tx }),
		Revoking: revoking(s.revoke, func(tx Store) optins.Store { return tx }), Agents: p.Agents, Now: p.Now,
	})
	s.notices = notices.New(notices.Ports{Store: st, Host: s.host, Now: p.Now})
	s.describer = runtime.NewDescriber(runtime.Ports{Agents: p.Agents, Webhooks: p.Webhooks, Envelopes: st, Systems: p.Systems})
	s.admission = admission.New(admission.Ports{
		Store: st, People: p.People, Caps: p.Caps, Describe: s.describer.Describe, Handles: s.handles, Now: p.Now,
	})
	s.envelopes = envelopes.New(envelopes.Ports{
		Store: st, Describe: s.service, Depth: s.admission.MessageDepth, End: s.End, Close: s.Close,
		Kinds: p.Accounts, Caps: p.Caps, Random: p.Random, Now: p.Now,
	})
	s.steps = stepcalls.New(stepcalls.Ports{Store: st, Close: s.Close, Now: p.Now})
	s.personal = personaldata.New(personaldata.Ports{
		Store: st, InTx: inTx(st, func(tx Store) personaldata.Store { return tx }),
		Holds: p.Holds, Owners: p.Owners, AsOwnerSees: s.log.AsOwnerSees, End: s.End,
		Erasures: p.Erasures, Demo: p.Demo, ErasedPage: p.ErasedPage, Now: p.Now,
	})
	return s
}

// inTx is the store's InTx as a part sees it: fn gets the part's narrow
// port on the transaction's store.
func inTx[P any](st Store, narrow func(Store) P) func(context.Context, func(context.Context, P) error) error {
	return func(ctx context.Context, fn func(context.Context, P) error) error {
		return st.InTx(ctx, func(ctx context.Context, tx Store) error { return fn(ctx, narrow(tx)) })
	}
}

// revokingIn is a part's Revoking port on the part's narrow store P.
type revokingIn[P any] = func(context.Context, handles.Event, func(context.Context, P, func(context.Context) error) error) error

// revoking is r's Revoking as a part sees it: fn gets the part's narrow
// port on the revocation's transaction, and an end that says no count.
func revoking[P any](r *revoke.Service[Store], narrow func(Store) P) revokingIn[P] {
	return func(ctx context.Context, e handles.Event, fn func(context.Context, P, func(context.Context) error) error) error {
		return r.Revoking(ctx, e, func(ctx context.Context, tx Store, end func(context.Context) (int, error)) error {
			return fn(ctx, narrow(tx), func(ctx context.Context) error {
				_, err := end(ctx)
				return err
			})
		})
	}
}

// service is how the webhooks' side describes a service account: its
// runtime and the host an external one sends to (Describe).
func (s *Service) service(ctx context.Context, agent uuid.UUID) (runtime.Runtime, string, error) {
	d, err := s.Describe(ctx, agent, identity.KindService)
	return d.Runtime, d.Host, err
}

// host is where an external agent's webhook sends to now, empty for any
// other agent (Describe), for the notices.
func (s *Service) host(ctx context.Context, agent uuid.UUID) (string, error) {
	d, err := s.Describe(ctx, agent, identity.KindService)
	return d.Host, err
}

// CapSizes are the caps per hour the operator set; every signed-in
// person reads them beside the switch.
func (s *Service) CapSizes() CapSizes { return s.p.CapSizes }

// Spent adds what a hosted run cost to the invocation of its reply
// (calllog.Service.Spent).
func (s *Service) Spent(ctx context.Context, replyID uuid.UUID, cost float64) error {
	return s.log.Spent(ctx, replyID, cost)
}
