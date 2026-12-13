// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// WithAudit records creating, changing, disabling and enabling an
// assistant in a.
func WithAudit(a Audit) Option { return func(s *Service) { s.audit = a } }

// NoAudit records nothing, for a service built without WithAudit.
type NoAudit struct{}

// Record implements the audit port by dropping the entry.
func (NoAudit) Record(context.Context, audit.Entry) {}

// record notes a change of the caller after it was saved. Details name the
// owner, the model and changed fields, never the instructions' text.
func (s *Service) record(ctx context.Context, action audit.Action, id uuid.UUID, details map[string]string) {
	p, _ := identity.PrincipalFrom(ctx) // every caller checked it
	s.audit.Record(ctx, audit.Entry{Action: action, Target: "assistants/" + id.String(), Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

func createdDetails(a Assistant) map[string]string {
	owner := string(OwnerOrganization)
	if a.OwnerID != nil {
		owner = a.OwnerID.String()
	}
	return map[string]string{"owner": owner, "provider": a.Provider, "model": a.Model, "browser": strconv.FormatBool(a.Browser),
		"workspace": strconv.FormatBool(a.Workspace), "web": strconv.FormatBool(a.Web), "connectors": limitDetail(a.Connectors)}
}

// limitDetail is a ConnectorLimit as the audit names it: "all", or the
// catalog ids it allows.
func limitDetail(l ConnectorLimit) string {
	if !l.Limited {
		return "all"
	}
	ids := make([]string, len(l.Connectors))
	for i, id := range l.Connectors {
		ids[i] = id.String()
	}
	return strings.Join(ids, ",")
}

// changeDetails names the fields a change set, and the model it chose.
func changeDetails(c Change, s Settings) map[string]string {
	var fields []string
	for name, set := range map[string]bool{
		"displayName": c.DisplayName != nil, "initials": c.Initials != nil, "provider": c.Provider != nil,
		"model": c.Model != nil, "instructions": c.Instructions != nil, "default": c.Default != nil,
		"browser": c.Browser != nil, "workspace": c.Workspace != nil, "web": c.Web != nil, "connectors": c.Connectors != nil,
	} {
		if set {
			fields = append(fields, name)
		}
	}
	slices.Sort(fields)
	d := map[string]string{"fields": strings.Join(fields, ",")}
	if c.Model != nil || c.Provider != nil {
		d["provider"], d["model"] = s.Provider, s.Model
	}
	if c.Browser != nil {
		d["browser"] = strconv.FormatBool(s.Browser)
	}
	if c.Workspace != nil {
		d["workspace"] = strconv.FormatBool(s.Workspace)
	}
	if c.Web != nil {
		d["web"] = strconv.FormatBool(s.Web)
	}
	if c.Connectors != nil {
		d["connectors"] = limitDetail(s.Connectors)
	}
	return d
}
