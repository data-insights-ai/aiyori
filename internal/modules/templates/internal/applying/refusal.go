// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// Why a part is refused: the scope an API key lacks, or the operation's
// own refusal by its code.

import (
	"context"
	"errors"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// as is ctx with the caller doing what scope allows: an API key without
// it is refused, as the scope's own operation would refuse it.
func as(ctx context.Context, scope string) (context.Context, error) {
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

// refusalOf is the refusal of an operation's error; an error that is no
// refusal (a store that failed) is returned as it is.
func refusalOf(err error) (*Refusal, error) {
	is := func(targets ...error) bool {
		return slices.ContainsFunc(targets, func(t error) bool { return errors.Is(err, t) })
	}
	switch {
	case is(identity.ErrForbidden, chat.ErrForbidden, workflows.ErrForbidden, assistant.ErrForbidden, datasets.ErrForbidden, documents.ErrForbidden):
		return &Refusal{Code: RefusedForbidden, Err: err}, nil
	case is(identity.ErrNotFound, chat.ErrNotFound, workflows.ErrNotFound, assistant.ErrNotFound, datasets.ErrNotFound, documents.ErrNotFound):
		return &Refusal{Code: RefusedNotFound, Err: err}, nil
	case is(identity.ErrConflict, chat.ErrConflict, workflows.ErrConflict, assistant.ErrConflict, datasets.ErrConflict, documents.ErrConflict,
		documents.ErrChanged):
		return &Refusal{Code: RefusedConflict, Err: err}, nil
	case is(identity.ErrInvalidInput, chat.ErrInvalidInput, workflows.ErrInvalidInput, assistant.ErrInvalidInput, datasets.ErrInvalidInput,
		documents.ErrInvalidInput):
		return &Refusal{Code: RefusedInvalid, Err: err}, nil
	}
	return nil, err
}

// Message is a refusal in English, by its code: the operation's own text
// may hold values, so it is not shown.
func (r Refusal) Message() string {
	switch r.Code {
	case RefusedForbidden:
		return "you may not create this part, or the API key lacks the scope of its operation"
	case RefusedNotFound:
		return "you do not reach what this part names"
	case RefusedEncrypted:
		return "the channel is end-to-end encrypted: the server reads nothing there, so this part cannot be in it"
	case RefusedConflict:
		return "this part is taken or at a limit"
	}
	return "this part does not hold"
}
