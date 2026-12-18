// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personaldata"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// Every error of the module, named once. The parts return them: the
// refusals every part shares come from internal/refusals, a refusal of
// one part from that part.
var (
	// ErrNotFound: a row that is none, or that the caller may not tell
	// apart from none.
	ErrNotFound = refusals.ErrNotFound
	// ErrForbidden: a caller without the right.
	ErrForbidden = refusals.ErrForbidden
	// ErrInvalidInput: a request the operation does not take.
	ErrInvalidInput = refusals.ErrInvalidInput
	// ErrConflict: a request the state does not allow now.
	ErrConflict = refusals.ErrConflict
	// ErrNotExternal: only an open external invocation gets a read handle.
	ErrNotExternal = handles.ErrNotExternal
	// Why a read handle does not read.
	ErrWithOwnerAccess = handles.ErrWithOwnerAccess
	ErrNoCredential    = handles.ErrNoCredential
	ErrHandleEnded     = handles.ErrEnded
	ErrHandleExpired   = handles.ErrExpired
	// ErrNoHolds: the service was built without the Holds port, so it
	// cannot tell what a legal hold keeps and removes nothing.
	ErrNoHolds = personaldata.ErrNoHolds
)
