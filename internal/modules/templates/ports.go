// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import (
	"context"
	"io/fs"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// Ports are what the service needs: the owners of the parts, which check
// them as they would create them, and the shipped definitions.
type Ports struct {
	Owners
	// Shipped holds the shipped definitions, one YAML file each
	// (templates/definitions).
	Shipped fs.FS
	// Store keeps the written templates and the policy.
	Store Store
	Audit Audit
	// Now defaults to time.Now.
	Now func() time.Time
}

// Audit records the changes of written templates and the policy, by
// identifiers.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Owners are the modules that create the parts and check them.
type Owners = definition.Owners

// Workflows is the workflows module: its catalog of kinds and the check
// of a definition without a channel.
type Workflows = definition.Workflows

// Skills is the assistant module's check of a skill's files.
type Skills = definition.Skills

// DataSets is the datasets module's check of a data set to create.
type DataSets = definition.DataSets

// Documents is the documents module's check of a document to create.
type Documents = definition.Documents

// Doing is ctx with the caller doing what scope allows: an API key without
// it is refused, as the scope's own operation would refuse it.
func Doing(ctx context.Context, scope string) (context.Context, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	q, err := p.Doing(scope)
	if err != nil {
		return nil, err
	}
	return identity.WithPrincipal(ctx, q), nil
}
