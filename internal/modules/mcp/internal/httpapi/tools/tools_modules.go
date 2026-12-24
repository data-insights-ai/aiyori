// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"reflect"

	"github.com/bds421/rho-kit/core/v2/validate"
	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// assistantRefusal is what an MCP client reads beyond the assistant
// tool's description: how the operation refuses what the person has not
// connected or allowed.
const assistantRefusal = " 409 says what the person must connect or allow first in the web app's settings, which no key can do."

// moduleTools are the modules' assistant tools as task tools, as the
// modules declare them (module.MCPTool): the assistant tool's name,
// description and input schema, each calling its one operation with the
// arguments its module makes of the input and answering what the
// operation answers. Each reaches the outside service its module
// connects, unless it is Inside or only Drafts.
func moduleTools(o *ops, logger *slog.Logger, declared []module.MCPTool) []httpapi.TaskTool {
	out := make([]httpapi.TaskTool, 0, len(declared))
	for _, d := range declared {
		description := d.Description
		if d.OwnData() {
			description += assistantRefusal
		}
		out = append(out, httpapi.TaskTool{
			Name: d.Name, Description: description, Schema: d.Schema,
			Offer:    withNeeds(httpapi.Offer{Title: d.Title, ReadOnly: !d.Writes, Destructive: d.Destructive, OpenWorld: d.OwnData()}, d.Operation),
			Register: moduleHandler(o, logger, d),
		})
	}
	return out
}

// moduleHandler registers d: its output schema is that of the type its
// operation answers, or of doneOut for one that answers nothing.
func moduleHandler(o *ops, logger *slog.Logger, d module.MCPTool) func(*kitmcp.Server, string, ...kitmcp.ToolOption) error {
	answer := reflect.TypeFor[doneOut]()
	if d.Answer != nil {
		answer = reflect.TypeOf(d.Answer)
	}
	register := httpapi.Handler(logger, func(ctx context.Context, in map[string]any) (any, error) {
		raw, err := fetch[jsontext.Value](ctx, o, d.Operation, d.Arguments(in))
		if err != nil {
			return nil, err
		}
		if d.Answer == nil {
			return doneOut{Done: d.Done}, nil
		}
		out := reflect.New(answer)
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, out.Interface()); err != nil {
				return nil, fmt.Errorf("decode the answer of %s: %w", d.Operation, err)
			}
		}
		return out.Interface(), nil
	})
	return func(srv *kitmcp.Server, name string, opts ...kitmcp.ToolOption) error {
		schema, err := validate.New().SchemaForType(answer)
		if err != nil {
			return fmt.Errorf("the answer of %s: %w", d.Operation, err)
		}
		raw, err := json.Marshal(schema)
		if err != nil {
			return err
		}
		return register(srv, name, append(opts, kitmcp.WithOutputSchema(raw))...)
	}
}
