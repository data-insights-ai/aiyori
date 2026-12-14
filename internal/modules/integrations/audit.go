// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Audit records changes to integrations; the audit log
// (audit.Service) satisfies it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// WithAudit records every change to integrations in a.
func WithAudit(a Audit) Option { return func(s *Service) { s.audit = a } }

// noAudit records nothing, for a service built without WithAudit.
type noAudit struct{}

func (noAudit) Record(context.Context, audit.Entry) {}

// record notes a change by the caller in ctx after it committed. Details
// name ids, never URLs (they may carry a token) or secrets.
func (s *Service) record(ctx context.Context, action audit.Action, target string, details map[string]string) {
	p, _ := identity.PrincipalFrom(ctx) // every change has a caller; a missing one records as unknown
	s.audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// RecordIntegration notes a change to i.
func (s *Service) RecordIntegration(ctx context.Context, action audit.Action, i Integration) {
	s.RecordChange(ctx, action, i, BearerKept)
}

// RecordChange notes a change to i and what it did to its bearer token,
// which the entry names as set or removed, never the token.
func (s *Service) RecordChange(ctx context.Context, action audit.Action, i Integration, bearer BearerOutcome) {
	details := map[string]string{"account": i.AccountID.String()}
	if bearer != BearerKept {
		details["bearer"] = string(bearer)
	}
	if i.ChannelID != (uuid.UUID{}) {
		details["channelId"] = i.ChannelID.String()
	}
	if i.Privileged {
		details["privileged"] = "true"
	}
	target := "webhooks/"
	if i.Kind == KindCommand {
		target = "slash-commands/"
	}
	s.record(ctx, action, target+i.ID.String(), details)
}
