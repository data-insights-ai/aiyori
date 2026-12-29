// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// toNewPoll is the poll a message is posted with; nil without one. The
// polls part checks it (polls.Prepare).
func toNewPoll(in *api.NewPoll) *chat.NewPoll {
	if in == nil {
		return nil
	}
	out := &chat.NewPoll{
		Options: in.Options, Multiple: in.Multiple != nil && *in.Multiple,
		ClosesAt: in.ClosesAt, RemindAt: in.RemindAt, RecordsDecision: in.RecordsDecision,
	}
	if in.Votes != nil {
		out.Votes = chat.PollVotes(*in.Votes)
	}
	if in.Ballot != nil {
		out.Ballot = chat.PollBallot(*in.Ballot)
	}
	return out
}

// toPoll is a poll as the caller sees it, for the API; nil for a message
// that is no poll.
func toPoll(v *chat.PollView) *api.Poll {
	if v == nil {
		return nil
	}
	out := &api.Poll{
		Multiple: v.Multiple, Votes: api.PollVotes(v.Votes), Ballot: api.PollBallot(v.Ballot),
		ClosesAt: v.ClosesAt, RemindAt: v.RemindAt, RecordsDecision: v.RecordsDecision, Voters: v.Voters,
		CanChange: v.CanChange, Options: make([]api.PollOption, len(v.Options)), Voted: v.Voted, CountsShown: v.CountsShown,
	}
	for i, o := range v.Options {
		out.Options[i] = api.PollOption{Value: o.Value, Label: o.Label, Votes: o.Votes}
	}
	if v.Mine != nil {
		out.MyChoice = &v.Mine
	}
	if v.Anonymous() {
		out.Linkable = &v.Linkable
	}
	return out
}

// toNewSealedPoll is the sealed poll a message is posted with; nil
// without one. The polls part checks it (polls.PrepareSealed).
func toNewSealedPoll(in *api.NewSealedPoll) *chat.NewSealedPoll {
	if in == nil {
		return nil
	}
	out := &chat.NewSealedPoll{ClosesAt: in.ClosesAt}
	if in.Votes != nil {
		out.Votes = chat.PollVotes(*in.Votes)
	}
	if in.Ballot != nil {
		out.Ballot = chat.PollBallot(*in.Ballot)
	}
	if in.KeyId != nil {
		out.KeyID = uuid.UUID(*in.KeyId)
	}
	if in.Digest != nil {
		var err error
		if out.Digest, err = b64.Strict().DecodeString(*in.Digest); err != nil {
			out.Digest = []byte{} // no digest's length, so it is refused
		}
	}
	return out
}

// toSealedPoll is a sealed poll as the caller sees it, for the API; nil
// for a message that is none.
func toSealedPoll(v *chat.SealedPollView) *api.SealedPoll {
	if v == nil {
		return nil
	}
	return &api.SealedPoll{
		Votes: api.PollVotes(v.Votes), Ballot: api.PollBallot(v.Ballot), ClosesAt: v.ClosesAt, ClosedAt: v.ClosedAt,
		Voters: v.Voters, Voted: v.Voted, CanVote: v.CanVote, CanChange: v.CanChange,
	}
}

// CastSealedBallot implements api.StrictServerInterface.
func (h *Handlers) CastSealedBallot(ctx context.Context, r api.CastSealedBallotRequestObject) (api.CastSealedBallotResponseObject, error) {
	m, err := h.parts.Polls.CastSealedBallot(ctx, uuid.UUID(r.MessageId), chat.SealedVoting{
		Ciphertext: r.Body.Ciphertext, Epoch: r.Body.Epoch, Replace: r.Body.Replace != nil && *r.Body.Replace,
	})
	if err != nil {
		return nil, err
	}
	return api.CastSealedBallot200JSONResponse(ToMessage(ctx, m)), nil
}

// ListSealedBallots implements api.StrictServerInterface.
func (h *Handlers) ListSealedBallots(ctx context.Context, r api.ListSealedBallotsRequestObject) (api.ListSealedBallotsResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, chat.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.parts.Polls.SealedBallots(ctx, uuid.UUID(r.MessageId), after, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	items := make([]api.SealedBallot, len(page.Items))
	for i, b := range page.Items {
		items[i] = api.SealedBallot{UserId: types.UUID(b.UserID), Ciphertext: b.Ciphertext, CastAt: b.CastAt}
	}
	return api.ListSealedBallots200JSONResponse{Items: items, NextCursor: nextCursor(page.Next)}, nil
}

// CloseSealedPoll implements api.StrictServerInterface.
func (h *Handlers) CloseSealedPoll(ctx context.Context, r api.CloseSealedPollRequestObject) (api.CloseSealedPollResponseObject, error) {
	m, err := h.parts.Polls.CloseSealed(ctx, uuid.UUID(r.MessageId))
	if err != nil {
		return nil, err
	}
	return api.CloseSealedPoll200JSONResponse(ToMessage(ctx, m)), nil
}
