// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import "github.com/data-insights-ai/aiyori/internal/chat/foreign"

// What a run read and what of it is foreign to the channel are the core's
// words (internal/chat/foreign), which the documents share.
type (
	// OriginKind is what a text of a run's material is.
	OriginKind = foreign.OriginKind
	// Origin is where a text of a run's material came from.
	Origin = foreign.Origin
	// Material is one text a run read or was given.
	Material = foreign.Material
	// Foreign is a URL or mention of an entry that no person who may post
	// in the channel wrote.
	Foreign = foreign.Found
)

// The kinds of material, and how many foreign values an entry keeps.
const (
	OriginMessage     = foreign.OriginMessage
	OriginTrigger     = foreign.OriginTrigger
	OriginToolResult  = foreign.OriginToolResult
	OriginFile        = foreign.OriginFile
	OriginInstruction = foreign.OriginInstruction
	MaxForeign        = foreign.MaxFound
)
