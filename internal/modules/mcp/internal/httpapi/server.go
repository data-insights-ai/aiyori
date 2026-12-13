// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi is the MCP endpoint (rho-kit httpx/mcp): task tools that
// take names and answer compactly (tasks.go), and describe_api and
// call_api over every operation of the contract, which Catalog reads.
// Each call is an operation's own HTTP request to the api's operations.
// LLMsTxt lists both for llms.txt.
package httpapi

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"
)

// Settings configure the endpoint.
type Settings struct {
	// Tasks are the task tools it offers (the tools package's All).
	Tasks Tasks
	// Version is the running release, announced in the handshake; "dev"
	// when empty, as getHealth says.
	Version string
	// MaxAnswer bounds the bytes of one operation's answer that a tool
	// result carries; a larger answer is refused, so the api holds at
	// most this much per call.
	MaxAnswer int64
	// MaxFile bounds a file that upload_file takes; a larger one goes over
	// HTTP (uploadAttachment), and so does a download over MaxAnswer.
	MaxFile int64
	// MaxTransfers bounds the tool calls that carry a file at once, each
	// holding up to MaxFile or MaxAnswer in memory; the rest wait.
	MaxTransfers int
	// MaxCalls bounds the operations one tool call makes.
	MaxCalls int
	// Limits are the rate limits each operation of a tool call counts
	// against (the key's); none leaves only MaxCalls.
	Limits []kitmcp.CallLimit
	// MaxRequest bounds the bytes of one request the endpoint reads.
	MaxRequest int64
	// OperationTimeout bounds one operation that moves no file, as rho-kit's
	// timeout bounds it over HTTP; the request of the tool call, a streaming
	// route, bounds the rest. Zero leaves only that.
	OperationTimeout time.Duration
	// Allows reports whether the caller's key may call an operation: its
	// scope, and for a key limited to channels whether it is open to one.
	// tools/list and describe_api show only what it allows.
	Allows func(context.Context, Tool) bool
	// Open reports whether the module of an operation is switched on now
	// (the operation's name); nil has every one open. tools/list leaves
	// out what is not open, and describe_api says that its module is
	// switched off rather than that the key may not call it.
	Open func(operation string) bool
	// InsufficientScope is the WWW-Authenticate value of the 403 that asks
	// a connected tool's client for the scopes named
	// (Calls.InsufficientScope). Nil (no authorization server) answers a
	// missing scope as for a key.
	InsufficientScope func(scopes []string) string
	Logger            *slog.Logger
}

// New is the MCP endpoint (Streamable HTTP, stateless, JSON answers). It
// offers task tools (send_message, read_conversation, catch_up, …) that
// take names and answer compactly, and describe_api and call_api for
// every operation of catalog. Each call is the operation's own HTTP
// request, given to api with the caller's context, so the scopes
// middleware and the services decide exactly as for a call over HTTP.
// The caller must already be authenticated by the context.
func New(catalog []Tool, api http.Handler, s Settings) (http.Handler, error) {
	if s.Tasks == nil || s.Allows == nil || s.MaxAnswer <= 0 || s.MaxFile <= 0 || s.MaxCalls <= 0 || s.MaxRequest <= 0 {
		return nil, errors.New("mcp: Settings need Tasks, Allows, MaxAnswer, MaxFile, MaxCalls and MaxRequest")
	}
	logger := cmp.Or(s.Logger, slog.Default())
	o := newOps(catalog, api, s)
	offered := map[string]Offer{}
	srv := kitmcp.NewServer(
		kitmcp.WithServerInfo("aiyori", cmp.Or(s.Version, "dev")),
		kitmcp.WithLogger(slog.New(quiet{logger.Handler()})),
		// The api decides every call, a deletion too; the hints of
		// tools/list tell clients which to confirm first.
		kitmcp.WithoutDestructiveGate(),
		// A key sees the tools whose operations it may call. It is a
		// convenience, not a boundary: tool names are public in llms.txt,
		// and every call is checked by the operations it makes.
		kitmcp.WithToolFilter(func(ctx context.Context, name string) bool {
			of, ok := offered[name]
			return ok && o.allowsAll(ctx, of.Needs)
		}),
		kitmcp.WithMaxRequestBytes(s.MaxRequest),
		kitmcp.WithCallLimits(s.Limits...),
	)
	for _, t := range s.Tasks(o, logger) {
		if !o.hasAll(t.Needs) {
			continue // its operations are not in the contract yet
		}
		opts := t.options(kitmcp.WithToolDescription(t.Description))
		if t.Schema != nil {
			schema, err := json.Marshal(t.Schema)
			if err != nil {
				return nil, fmt.Errorf("tool %s: %w", t.Name, err)
			}
			opts = append(opts, kitmcp.WithInputSchema(schema))
		}
		if err := t.Register(srv, t.Name, opts...); err != nil {
			return nil, fmt.Errorf("tool %s: %w", t.Name, err)
		}
		offered[t.Name] = t.Offer
		if len(t.Needs)+len(t.May) > 0 {
			o.needs[t.Name] = slices.Concat(t.Needs, t.May)
		}
	}
	served := srv.HTTP()
	if s.InsufficientScope != nil {
		served = withStepUp(served, o)
	}
	return guard(served, o), nil
}

func (o *Ops) hasAll(names []string) bool {
	for _, n := range names {
		if !o.has(n) {
			return false
		}
	}
	return true
}

// toolKey carries the name of the task tool whose operations a call makes.
type toolKey struct{}

// Tasks lists the task tools on the operations o, each logging its
// internal errors to logger.
type Tasks func(o *Ops, logger *slog.Logger) []TaskTool

// Offer is what tools/list says of a tool and who sees it.
type Offer struct {
	Title string
	// Needs are the operations it calls; a key that may not call each
	// of them does not see it.
	Needs []string
	// May are the operations it may call beyond Needs, which it does
	// without when they refuse (names and lookups): they do not hide it.
	// It calls nothing else (Ops.Do refuses), and a connected tool lacking
	// a scope of Needs or May is asked for it before the tool runs.
	May                                          []string
	ReadOnly, Destructive, Idempotent, OpenWorld bool
}

// TaskTool is a tool beyond the catalog's operations, which calls them.
type TaskTool struct {
	Offer
	Name, Description string
	// Schema is its input's JSON Schema when another spec owns it (a
	// module's assistant tool); nil derives it from the handler's input.
	Schema   map[string]any
	Register func(*kitmcp.Server, string, ...kitmcp.ToolOption) error
}

// options are the tool's title and hints.
func (o Offer) options(opts ...kitmcp.ToolOption) []kitmcp.ToolOption {
	opts = append(opts, kitmcp.WithAnnotations(kitmcp.Annotations{
		Title: o.Title, ReadOnly: o.ReadOnly, Idempotent: o.Idempotent, OpenWorld: o.OpenWorld,
	}))
	if o.Destructive {
		opts = append(opts, kitmcp.WithDestructive())
	}
	return opts
}

// Handler makes a task tool's failure a tool error the agent reads: a
// refusal or a problem with its text, anything else as an internal
// error that is logged. A connected tool lacking a scope the tool may need
// runs none of it (preflight); the tool's operations know its name
// (toolKey), so Ops.Do refuses one it does not declare.
func Handler[In, Out any](logger *slog.Logger, fn func(context.Context, In) (Out, error)) func(*kitmcp.Server, string, ...kitmcp.ToolOption) error {
	h := func(ctx context.Context, in In) (Out, error) {
		out, err := fn(ctx, in)
		if err == nil {
			return out, nil
		}
		var failed Out
		_, isRefusal := errors.AsType[refusal](err)
		_, isProblem := errors.AsType[Problem](err)
		if isRefusal || isProblem {
			return failed, kitmcp.NewToolError(err.Error(), nil)
		}
		logger.ErrorContext(ctx, "mcp: task tool failed", slog.Any("error", err))
		return failed, kitmcp.NewToolError("the call failed inside Aiyori; try again, or call the operation with call_api", err)
	}
	return func(srv *kitmcp.Server, name string, opts ...kitmcp.ToolOption) error {
		return kitmcp.Register(srv, name, func(ctx context.Context, in In) (Out, error) {
			if preflight(ctx, name) {
				var refused Out
				return refused, kitmcp.NewToolError("the connection lacks a scope this tool needs; sign in again to grant it", nil)
			}
			return h(context.WithValue(ctx, toolKey{}, name), in)
		}, opts...)
	}
}

// quiet drops the SDK's notes below warn: in stateless mode it tells of a
// session connecting and leaving on every request.
type quiet struct{ slog.Handler }

func (q quiet) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn && q.Handler.Enabled(ctx, level)
}

func (q quiet) WithAttrs(attrs []slog.Attr) slog.Handler { return quiet{q.Handler.WithAttrs(attrs)} }

func (q quiet) WithGroup(name string) slog.Handler { return quiet{q.Handler.WithGroup(name)} }
