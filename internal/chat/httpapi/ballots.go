// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/base64"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// b64 is a binary field as the API writes it.
var b64 = base64.StdEncoding

// binary decodes the fields of a request into what each is for; the
// contract bounds their lengths.
func binary(fields map[string]struct {
	in  string
	out *[]byte
},
) error {
	for name, f := range fields {
		raw, err := b64.Strict().DecodeString(f.in)
		if err != nil {
			return fmt.Errorf("%w: %s: not standard base64", chat.ErrInvalidInput, name)
		}
		*f.out = raw
	}
	return nil
}

// CreateBallotKey implements api.StrictServerInterface.
func (h *Handlers) CreateBallotKey(ctx context.Context, _ api.CreateBallotKeyRequestObject) (api.CreateBallotKeyResponseObject, error) {
	k, err := h.parts.Polls.BallotKey(ctx)
	if err != nil {
		return nil, err
	}
	return api.CreateBallotKey200JSONResponse{Id: types.UUID(k.ID), PublicKey: b64.EncodeToString(k.Public)}, nil
}

// IssueBallotToken implements api.StrictServerInterface.
func (h *Handlers) IssueBallotToken(ctx context.Context, r api.IssueBallotTokenRequestObject) (api.IssueBallotTokenResponseObject, error) {
	in := polls.TokenRequest{DeviceID: uuid.UUID(r.Body.DeviceId), Generation: r.Body.Generation, Epoch: r.Body.Epoch}
	err := binary(map[string]struct {
		in  string
		out *[]byte
	}{"digest": {r.Body.Digest, &in.Digest}, "blinded": {r.Body.Blinded, &in.Blinded}, "signature": {r.Body.Signature, &in.Signature}})
	if err != nil {
		return nil, err
	}
	signed, err := h.parts.Polls.IssueToken(ctx, uuid.UUID(r.MessageId), in)
	if err != nil {
		return nil, err
	}
	return api.IssueBallotToken200JSONResponse{BlindSignature: b64.EncodeToString(signed)}, nil
}

// ListBallotTokens implements api.StrictServerInterface.
func (h *Handlers) ListBallotTokens(ctx context.Context, r api.ListBallotTokensRequestObject) (api.ListBallotTokensResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, chat.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, erased, err := h.parts.Polls.BallotTokens(ctx, uuid.UUID(r.MessageId), after, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ListBallotTokens200JSONResponse{Items: make([]api.BallotTokenHolder, len(page.Items)), Erased: erased, NextCursor: nextCursor(page.Next)}
	for i, t := range page.Items {
		out.Items[i] = api.BallotTokenHolder{
			UserId: types.UUID(t.UserID), Generation: t.Generation, Epoch: t.Epoch,
			Digest: b64.EncodeToString(t.Digest), Blinded: b64.EncodeToString(t.Blinded), Signature: b64.EncodeToString(t.Signature),
		}
	}
	return out, nil
}

// ListAnonymousBallots implements api.StrictServerInterface. A page's
// cursor is its last ballot's key.
func (h *Handlers) ListAnonymousBallots(ctx context.Context, r api.ListAnonymousBallotsRequestObject) (api.ListAnonymousBallotsResponseObject, error) {
	var after []byte
	if r.Params.Cursor != nil {
		var err error
		if after, err = b64.Strict().DecodeString(*r.Params.Cursor); err != nil {
			return nil, fmt.Errorf("%w: cursor", chat.ErrInvalidInput)
		}
	}
	page, err := h.parts.Polls.AnonymousBallots(ctx, uuid.UUID(r.MessageId), after, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ListAnonymousBallots200JSONResponse{Items: make([]api.AnonymousBallot, len(page.Items)), TooFew: page.TooFew}
	for i, b := range page.Items {
		out.Items[i] = api.AnonymousBallot{
			Key: b64.EncodeToString(b.Key), Randomizer: b64.EncodeToString(b.Randomizer), Token: b64.EncodeToString(b.Token),
			Revision: b.Revision, Nonce: b64.EncodeToString(b.Nonce), Ciphertext: b64.EncodeToString(b.Ciphertext), Signature: b64.EncodeToString(b.Signature),
		}
	}
	if page.Next != nil {
		out.NextCursor = new(b64.EncodeToString(page.Next))
	}
	return out, nil
}

// CastAnonymousBallot implements api.StrictServerInterface; its route
// writes no trace of the request (internal/app/unrecorded).
func (h *Handlers) CastAnonymousBallot(ctx context.Context, r api.CastAnonymousBallotRequestObject) (api.CastAnonymousBallotResponseObject, error) {
	in := r.Body.Ballot
	b := chat.AnonymousBallot{MessageID: uuid.UUID(r.Body.PollId), Revision: in.Revision}
	err := binary(map[string]struct {
		in  string
		out *[]byte
	}{
		"key": {in.Key, &b.Key}, "randomizer": {in.Randomizer, &b.Randomizer}, "token": {in.Token, &b.Token},
		"nonce": {in.Nonce, &b.Nonce}, "ciphertext": {in.Ciphertext, &b.Ciphertext}, "signature": {in.Signature, &b.Signature},
	})
	if err != nil {
		return nil, err
	}
	if err := h.parts.Polls.CastAnonymousBallot(ctx, b); err != nil {
		return nil, err
	}
	return api.CastAnonymousBallot204Response{}, nil
}
