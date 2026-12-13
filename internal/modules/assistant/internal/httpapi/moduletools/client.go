// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletools

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// Client reaches the api's handler from the work role.
type Client struct {
	base *url.URL
	http *http.Client
}

// NewClient is a client of the api at base, over h, which carries the
// work role's certificate; nil without a base: runs offer no module's
// tool.
func NewClient(base *url.URL, h *http.Client) *Client {
	if base == nil {
		return nil
	}
	return &Client{base: base, http: h}
}

// Tools lists the tools the run is offered, and what it misses.
func (c *Client) Tools(ctx context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	var out module.ToolOffer
	err := c.post(ctx, c.base.JoinPath("internal", "assistant-tools", "list"), at, &out)
	return out, err
}

// ErrTool is a tool's call that did not reach the module or failed there:
// the model reads Problem.
type ErrTool struct{ Problem string }

func (e *ErrTool) Error() string { return e.Problem }

// ToolProblem is what the model reads (tools.WithModuleTools).
func (e *ErrTool) ToolProblem() string { return e.Problem }

// Call calls a tool with the person's yes to it, if any; a failure the
// module explains is an *ErrTool.
func (c *Client) Call(
	ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value, confirmation uuid.UUID,
) (module.ToolResult, error) {
	var a callAnswer
	req := callRequest{At: at, Name: name, Input: input, Confirmation: confirmation}
	if err := c.post(ctx, c.base.JoinPath("internal", "assistant-tools", "call"), req, &a); err != nil {
		return module.ToolResult{}, err
	}
	if a.Problem != "" {
		return module.ToolResult{}, &ErrTool{Problem: a.Problem}
	}
	return a.ToolResult, nil
}

// Recipients asks whom a call of a tool reaches; ErrUnresolved when the
// module could not say.
func (c *Client) Recipients(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) ([]string, error) {
	var a recipientsAnswer
	if err := c.post(ctx, c.base.JoinPath("internal", "assistant-tools", "recipients"), callRequest{At: at, Name: name, Input: input}, &a); err != nil {
		return nil, err
	}
	if a.Unknown {
		return nil, tools.ErrUnresolved
	}
	return a.To, nil
}

func (c *Client) post(ctx context.Context, target *url.URL, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	// #nosec G704 -- the api's internal port from SANDBOX_INPUTS_URL, with a fixed path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// #nosec G704 -- as above: the api's internal port
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("assistant tools: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		// The api grants the run nothing (any more): a key revoked, a
		// grant ended, a run it never granted.
		return fmt.Errorf("assistant tools: %w", tools.ErrNotGranted)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("assistant tools: status %d", resp.StatusCode)
	}
	return json.UnmarshalRead(io.LimitReader(resp.Body, maxResult), out)
}

// Use has the api count a call of the work role's own tools in run that
// the trust rule lets run, with its outside recipients: the api counts at
// its own time against the caps it reads for the rule, a rule of the
// run's chain, as only it writes the count (runs.TrustUses).
func (c *Client) Use(ctx context.Context, run, rule uuid.UUID, external int) (bool, runs.Caps, error) {
	var a useAnswer
	req := useRequest{Run: run, Rule: rule, External: external}
	if err := c.post(ctx, c.base.JoinPath("internal", "assistant-tools", "trust-uses"), req, &a); err != nil {
		return false, runs.Caps{}, err
	}
	return a.OK, runs.Caps{Calls: a.Calls, External: a.External}, nil
}

// Uses are the work role's runs.TrustUses of one run (Run): it reads a
// rule's count from the database (Reads) and has the api write it
// (Counts); without the api every call a rule lifts asks the person.
type Uses struct {
	Run   uuid.UUID
	Reads interface {
		Within(ctx context.Context, rule uuid.UUID, at time.Time, external int, caps runs.Caps) (bool, runs.Caps, error)
	}
	Counts *Client
}

// errNoCount: the work role has no api to count a rule's use with.
var errNoCount = errors.New("assistant tools: no api counts the trust rules' uses")

// UseWithin implements runs.TrustUses; the api counts at its own time
// against the caps it reads, whatever at and caps say.
func (u Uses) UseWithin(ctx context.Context, rule uuid.UUID, _ time.Time, external int, _ runs.Caps) (bool, runs.Caps, error) {
	if u.Counts == nil {
		return false, runs.Caps{}, errNoCount
	}
	return u.Counts.Use(ctx, u.Run, rule, external)
}

// Within implements runs.TrustUses.
func (u Uses) Within(ctx context.Context, rule uuid.UUID, at time.Time, external int, caps runs.Caps) (bool, runs.Caps, error) {
	return u.Reads.Within(ctx, rule, at, external, caps)
}
