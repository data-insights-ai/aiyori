// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"time"
	"unicode/utf8"

	llm "github.com/bds421/rho-llm"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// streamIdle bounds the wait for the provider's first bytes and each
// silence between them; the run's context bounds the whole call.
const streamIdle = 30 * time.Second

// Stream implements assistant.Writer: one streamed request, one round of
// the run's tool use (internal/modules/assistant/rounds.go), with the system
// prompt apart from the conversation, the tools the call offers and the
// rounds so far (request). The model's text streams; its tool calls come
// once the request ended. rho-llm retries a request that fails before its
// first bytes; a failure after them ends the answer. The usage is the
// round's; one stopped or failed before the provider reported its usage
// counts as estimated, one the provider refused as nothing (paidFor).
func (p *Provider) Stream(ctx context.Context, c runs.Call) iter.Seq2[runs.Delta, error] {
	return func(yield func(runs.Delta, error) bool) {
		client, err := p.client(llm.Config{
			Provider: c.Provider, Model: c.Model, APIKey: string(c.Secret), MaxTokens: c.MaxTokens, Timeout: streamIdle,
			BlockPrivateBaseURL: true, MaxRetries: 3,
		})
		if err != nil {
			yield(runs.Delta{Usage: &runs.Usage{Model: c.Model}}, fmt.Errorf("rho-llm client: %w", mapErr(err)))
			return
		}
		defer func() { _ = client.Close() }()
		req := request(c)
		resp, ok, err := p.round(ctx, client, req, yield)
		if !ok {
			return
		}
		used := paidFor(c, req, resp, err)
		if err == nil {
			for i := range resp.ToolCalls {
				if !yield(runs.Delta{Call: toolCall(&resp.ToolCalls[i])}, nil) {
					return
				}
			}
		}
		yield(runs.Delta{Usage: &used}, mapErr(err))
	}
}

// round streams one request's text; ok is false when the reader stopped.
func (p *Provider) round(ctx context.Context, client llm.Client, req llm.Request, yield func(runs.Delta, error) bool) (*llm.Response, bool, error) {
	var folded llm.StreamAccumulator
	for ev, err := range client.Stream(ctx, req) {
		folded.Add(ev)
		if err != nil {
			return folded.Response(), true, err
		}
		if ev.Type == llm.EventContent && ev.Text != "" && !yield(runs.Delta{Text: runs.Storable(ev.Text)}, nil) {
			return folded.Response(), false, nil
		}
	}
	return folded.Response(), true, nil
}

// client is the fake's or the script's client for its provider, rho-llm's
// for any other.
func (p *Provider) client(cfg llm.Config) (llm.Client, error) {
	switch cfg.Provider {
	case Fake:
		return p.fakeClient, nil
	case Scripted:
		return p.scripted, nil
	}
	return p.newClient(cfg)
}

// estimateRunes is how many characters the estimate counts a token: fewer
// than providers do on average, so it counts more tokens than they bill.
const estimateRunes = 3

// Estimate implements assistant.Writer: the whole request (the rounds so
// far and the tools too) and text counted at estimateRunes a token,
// priced as a response would be.
func (p *Provider) Estimate(c runs.Call, text string) runs.Usage {
	req := request(c)
	return estimate(c, utf8.RuneCountInString(req.System)+jsonRunes(req.Messages)+jsonRunes(req.Tools), utf8.RuneCountInString(text))
}

// paidFor is the usage of a round that ended with err, as the provider
// reported it. A refused request (refused) costs nothing, a round
// stopped before it reported any is paid at the estimate; one stopped
// after the input count but before the final output count pays at least
// for what it streamed.
func paidFor(c runs.Call, req llm.Request, resp *llm.Response, err error) runs.Usage {
	paid := *usageOf(c, resp)
	switch {
	case err == nil:
		return paid
	case !reported(paid) && refused(err) && resp.Content == "" && resp.Thinking == "" && len(resp.ToolCalls) == 0:
		return paid
	case !reported(paid):
		return estimateRound(c, req, resp)
	}
	if wrote := writtenRunes(resp)/estimateRunes + 1; resp.OutputTokens+resp.ThinkingTokens < wrote {
		r := *resp
		r.OutputTokens = wrote - r.ThinkingTokens
		return *usageOf(c, &r)
	}
	return paid
}

// estimateRound is what a round costs at most that ended without usage:
// its whole request, tool results and tool schemas included, as JSON,
// which counts more than the provider reads, and what it wrote.
func estimateRound(c runs.Call, req llm.Request, resp *llm.Response) runs.Usage {
	in := utf8.RuneCountInString(req.System) + jsonRunes(req.Messages) + jsonRunes(req.Tools)
	return estimate(c, in, writtenRunes(resp))
}

// writtenRunes is how much a round wrote: text, thinking and tool calls.
func writtenRunes(resp *llm.Response) int {
	return utf8.RuneCountInString(resp.Content) + utf8.RuneCountInString(resp.Thinking) + jsonRunes(resp.ToolCalls)
}

func estimate(c runs.Call, in, out int) runs.Usage {
	return *usageOf(c, &llm.Response{Model: c.Model, InputTokens: in/estimateRunes + 1, OutputTokens: out/estimateRunes + 1})
}

// jsonRunes is the length of v as JSON; what cannot be encoded counts
// nothing, as the provider would refuse it.
func jsonRunes(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return utf8.RuneCount(b)
}

// reported is whether the provider reported any usage for a round.
func reported(u runs.Usage) bool {
	return u.InputTokens+u.OutputTokens+u.CacheReadTokens+u.CacheWriteTokens > 0 || u.CostUSD > 0
}

// usageOf is a response's usage and its cost by rho-llm's price list,
// or the fake's own.
func usageOf(c runs.Call, r *llm.Response) *runs.Usage {
	model := cmp.Or(r.Model, c.Model)
	cost := llm.EstimateCost(llm.CostInput{
		Model: model, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, ThinkingTokens: r.ThinkingTokens,
		CacheCreateTokens: r.CacheCreationTokens, CacheReadTokens: r.CacheReadTokens, CacheCreate1hTokens: r.CacheCreation1hTokens,
	})
	u := &runs.Usage{
		Model: model, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens + r.ThinkingTokens,
		CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheCreationTokens, CostUSD: cost,
		CutOff: r.StopReason == llm.StopMaxTokens,
	}
	if c.Provider == Fake || c.Provider == Scripted {
		u.CostUSD = float64(r.InputTokens)*fakeInputPrice + float64(r.OutputTokens)*fakeOutputPrice
	}
	return u
}

// mapErr turns rho-llm's errors into the assistant module's, so the
// thread says what went wrong; the context's errors stay as they are.
func mapErr(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return err
	case llm.IsAuthError(err), llm.IsQuotaExhausted(err):
		return fmt.Errorf("%w: %w", assistant.ErrKeyRejected, err)
	case llm.IsRetryable(err), llm.IsRateLimited(err), llm.IsOverloaded(err):
		return fmt.Errorf("%w: %w", assistant.ErrUnavailable, err)
	default:
		return err
	}
}
