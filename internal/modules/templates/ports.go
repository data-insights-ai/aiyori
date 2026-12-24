// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import (
	"io/fs"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// Ports are what the service needs: the owners of the parts, which check
// them as they would create them, and the shipped definitions.
type Ports struct {
	Owners
	// Shipped holds the shipped definitions, one YAML file each
	// (templates/definitions).
	Shipped fs.FS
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
