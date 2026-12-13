// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"
)

type describeIn struct {
	Tag       string `json:"tag,omitempty" jsonschema:"List this tag's operations"`
	Operation string `json:"operation,omitempty" jsonschema:"Describe this operation fully"`
}

type tagInfo struct {
	Tag        string `json:"tag"`
	Operations int    `json:"operations"`
}

type operationInfo struct {
	Name    string `json:"name"`
	Call    string `json:"call"`
	Summary string `json:"summary"`
}

type describeOut struct {
	Tags        []tagInfo       `json:"tags,omitempty"`
	Operations  []operationInfo `json:"operations,omitempty"`
	Name        string          `json:"name,omitempty"`
	Description string          `json:"description,omitempty"`
	InputSchema any             `json:"input_schema,omitempty"`
	Note        string          `json:"note,omitempty"`
}

// DescribeAPI lists the operations the caller's key may call: by tag,
// within a tag, or one with its input schema for call_api.
func (o *Ops) DescribeAPI(ctx context.Context, in describeIn) (describeOut, error) {
	if in.Operation != "" {
		t, ok := o.byName[in.Operation]
		if !ok {
			return describeOut{}, Problem(fmt.Sprintf("there is no operation %s; describe_api with a tag lists them", in.Operation))
		}
		var schema any
		if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
			return describeOut{}, err
		}
		out := describeOut{Name: t.Name, Description: t.Description, InputSchema: schema}
		switch {
		case !o.allows(ctx, t):
			out.Note = "this key may not call it"
		case o.open != nil && !o.open(t.Name):
			out.Note = "its module is switched off: it answers switched-off (503) until an admin switches it on"
		}
		return out, nil
	}
	var out describeOut
	for _, t := range o.tools {
		if !o.callable(ctx, t) {
			continue
		}
		switch {
		case in.Tag == "":
			if i := slices.IndexFunc(out.Tags, func(g tagInfo) bool { return g.Tag == t.Tag }); i >= 0 {
				out.Tags[i].Operations++
			} else {
				out.Tags = append(out.Tags, tagInfo{Tag: t.Tag, Operations: 1})
			}
		case t.Tag == in.Tag:
			out.Operations = append(out.Operations, operationInfo{Name: t.Name, Call: t.Method + " " + BasePath + t.Path, Summary: t.Summary})
		}
	}
	if in.Tag != "" && len(out.Operations) == 0 {
		out.Note = "no operation of this tag that this key may call"
	}
	return out, nil
}

type callIn struct {
	Operation      string         `json:"operation" jsonschema:"required,An operation's name from describe_api"`
	Arguments      map[string]any `json:"arguments,omitempty" jsonschema:"Its path and query parameters and its body; describe_api gives the schema"`
	IdempotencyKey string         `json:"idempotency_key,omitempty" jsonschema:"max=200,pattern=^[!-~]+$,A key of yours (such as a UUID) that makes a retry of a POST safe: the same key and arguments within 24 hours do it once and answer as the first time"`
}

// CallAPI calls any operation the key may call, as over HTTP. The answer
// is its Result as JSON text and, for a file, the file as an image or an
// embedded resource; a refusal (status 400 and up) is a tool error with
// that JSON as its text.
func (o *Ops) CallAPI(ctx context.Context, in callIn) (kitmcp.Contents, error) {
	ctx = WithIdempotencyKey(ctx, in.IdempotencyKey)
	rec, err := o.Do(ctx, in.Operation, in.Arguments)
	if err != nil {
		return nil, err
	}
	res, err := rec.Result()
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("encode the answer: %w", err)
	}
	if res.Status >= http.StatusBadRequest {
		return nil, Problem(text)
	}
	out := kitmcp.Contents{kitmcp.Text(text)}
	if res.File {
		out = append(out, rec.Content(res, fileURI(in.Operation, res.FileName)))
	}
	return out, nil
}

// fileURI names a file an operation answered, for an embedded resource.
func fileURI(operation, name string) string {
	return "urn:aiyori:" + operation + ":" + url.PathEscape(cmp.Or(name, "file"))
}
