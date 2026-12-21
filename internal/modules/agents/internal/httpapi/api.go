// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// basePath is where the API's operations are.
const basePath = "/api/v1"

// maxAnswer bounds what one operation answers inside the endpoint: a
// message, a confirmation list or an assistant is a few KiB.
const maxAnswer = 1 << 20

// ops calls the API's operations inside the api, each as its own request
// with the caller's context.
type ops struct {
	api http.Handler
}

// refusal is an operation's answer that is not a success, with the detail
// the API gave.
type refusal struct {
	op     string
	status int
	detail string
}

func (r *refusal) Error() string {
	switch r.status {
	case http.StatusUnauthorized:
		return "the API key is unknown, expired or revoked"
	case http.StatusForbidden:
		return fmt.Sprintf("%s was refused: %s", r.op, cmp.Or(r.detail, "the key or its account may not do this"))
	case http.StatusNotFound:
		return fmt.Sprintf("%s: not found, or out of this key's reach (a key limited to channels reaches only those)", r.op)
	}
	return fmt.Sprintf("%s answered %d: %s", r.op, r.status, cmp.Or(r.detail, http.StatusText(r.status)))
}

// call runs one operation and decodes its JSON answer into out.
func call[T any](ctx context.Context, o ops, op, method, path string, body any) (T, error) {
	var out T
	in := io.Reader(http.NoBody)
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return out, err
		}
		in = bytes.NewReader(raw)
	}
	// #nosec G704 -- a path of the API, served by the handler in this process; it never leaves it
	req, err := http.NewRequestWithContext(ctx, method, basePath+path, in)
	if err != nil {
		return out, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := &recorder{header: http.Header{}}
	o.api.ServeHTTP(rec, req)
	if rec.over {
		return out, fmt.Errorf("agents: the answer of %s is larger than %d bytes", op, maxAnswer)
	}
	if rec.code() >= http.StatusMultipleChoices {
		var p struct {
			Detail string `json:"detail"`
			Title  string `json:"title"`
		}
		_ = json.Unmarshal(rec.body.Bytes(), &p) // a problem without details still has its status
		return out, &refusal{op: op, status: rec.code(), detail: cmp.Or(p.Detail, p.Title)}
	}
	if rec.body.Len() > 0 {
		if err := json.Unmarshal(rec.body.Bytes(), &out); err != nil {
			return out, fmt.Errorf("agents: decode the answer of %s: %w", op, err)
		}
	}
	return out, nil
}

// assistant is the directory's entry of an enabled assistant: the
// directory is open to every key, a key limited to channels too, and
// names no channel; asking the assistant is decided where the message is
// posted.
func (o ops) assistant(ctx context.Context, id string) (api.DirectoryEntry, error) {
	list, err := call[api.DirectoryEntryList](ctx, o, "getDirectoryEntries", http.MethodGet, "/directory/entries?id="+url.QueryEscape(id), nil)
	if err != nil {
		return api.DirectoryEntry{}, err
	}
	for _, e := range list.Items {
		if e.Id.String() == id && hosted(e) && (e.Disabled == nil || !*e.Disabled) {
			return e, nil
		}
	}
	return api.DirectoryEntry{}, &refusal{op: "getDirectoryEntries", status: http.StatusNotFound, detail: "no such assistant"}
}

func (o ops) message(ctx context.Context, id string) (api.Message, error) {
	return call[api.Message](ctx, o, "getMessage", http.MethodGet, "/messages/"+url.PathEscape(id), nil)
}

func (o ops) post(ctx context.Context, channelID string, m api.NewMessage) (api.Message, error) {
	return call[api.Message](ctx, o, "postMessage", http.MethodPost, "/channels/"+url.PathEscape(channelID)+"/messages", m)
}

func (o ops) direct(ctx context.Context, assistantID types.UUID) (api.Channel, error) {
	return call[api.Channel](ctx, o, "openDirectChannel", http.MethodPost, "/direct-channels", api.DirectChannelRequest{UserIds: []types.UUID{assistantID}})
}

// confirmations are the tool calls that wait for the caller: the first
// page of their proposals of kind toolCall, each as the assistant module
// describes it.
func (o ops) confirmations(ctx context.Context) ([]api.AgentConfirmation, error) {
	list, err := call[api.ProposalList](ctx, o, "listProposals", http.MethodGet, "/proposals?kind=toolCall&limit=200", nil)
	if err != nil {
		return nil, err
	}
	out := make([]api.AgentConfirmation, 0, len(list.Items))
	for _, p := range list.Items {
		raw, err := json.Marshal(p.Details)
		if err != nil {
			return nil, err
		}
		var c api.AgentConfirmation
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("agents: decode a tool call of listProposals: %w", err)
		}
		out = append(out, c)
	}
	return out, nil
}

// decide approves c, the call as it was shown, or refuses it.
func (o ops) decide(ctx context.Context, c api.AgentConfirmation, confirm bool) error {
	path := "/proposals/" + url.PathEscape(c.Id.String())
	if !confirm {
		_, err := call[struct{}](ctx, o, "rejectProposal", http.MethodPost, path+"/rejection", nil)
		return err
	}
	edits := map[string]any{"callHash": c.CallHash}
	_, err := call[api.ProposalOutcome](ctx, o, "acceptProposal", http.MethodPost, path+"/acceptance", api.ProposalAcceptance{Edits: &edits})
	return err
}

// recorder keeps an operation's answer, up to maxAnswer.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
	over   bool
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *recorder) Write(p []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if r.body.Len()+len(p) > maxAnswer {
		r.over = true
		return len(p), nil
	}
	return r.body.Write(p)
}

func (r *recorder) code() int { return cmp.Or(r.status, http.StatusOK) }

// hosted reports whether e is an agent that runs in Aiyori, the only one
// A2A and AG-UI ask.
func hosted(e api.DirectoryEntry) bool {
	return e.Kind == api.KindAgent && e.Runtime != nil && *e.Runtime == api.AgentRuntimeHosted
}
