// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// A data set of AudienceOwn (docs/explanation/data-sets.md, "Who sees
// it"): it stores a tool and its arguments, and the tool is called with
// each reader's own connection once that reader agreed to exactly those.

// Source is the reading tool a data set of AudienceOwn calls.
type Source struct {
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
	// Rows is the answer's field that holds the rows; empty for the only
	// one that holds an array.
	Rows string `json:"rows,omitempty"`
	// Group is what the tool reads (module.AssistantTool.Group), by which a
	// reader who is not offered it learns that they connect it.
	Group string `json:"group"`
}

const (
	maxArguments  = 4 << 10
	maxSourceRows = 1000
	// SourceLimiter names the limiter of a reader's calls (WithSources).
	SourceLimiter = "datasets-sources"
	// SourceCallsPerMinute is how often one reader's screens call tools.
	SourceCallsPerMinute = 30
)

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func (src *Source) normalize() error {
	if !toolName.MatchString(src.Tool) || utf8.RuneCountInString(src.Rows) > maxName {
		return fmt.Errorf("%w: source: a tool and the field of its rows", ErrInvalidInput)
	}
	if src.Arguments == nil {
		src.Arguments = map[string]any{}
	}
	b, err := json.Marshal(src.Arguments)
	if err != nil || len(b) > maxArguments {
		return fmt.Errorf("%w: source.arguments: an object of at most %d bytes", ErrInvalidInput, maxArguments)
	}
	return nil
}

// fingerprint is what a reader agrees to: the tool with its arguments.
func (src Source) fingerprint() (string, error) {
	b, err := json.Marshal([]any{src.Tool, src.Arguments}, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// Tool is a reading tool of the caller's connections.
type Tool struct {
	module.AssistantTool
	// Released says the admins let data sets call it.
	Released bool
}

// Tools lists the reading tools the caller's connections offer that a data
// set may call; an admin sees those not released too.
func (s *Service) Tools(ctx context.Context) ([]Tool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	offer, pol, err := s.offered(ctx, p, uuid.UUID{})
	if err != nil {
		return nil, err
	}
	out := []Tool{}
	for _, t := range offer.Tools {
		if released := slices.Contains(pol.Tools, t.Name); released || p.ActsAsAdmin() {
			out = append(out, Tool{AssistantTool: t, Released: released})
		}
	}
	return out, nil
}

// offered are the tools p's connections offer that only read, whatever the
// policy releases. A tool that writes or sends never answers a data set.
func (s *Service) offered(ctx context.Context, p identity.Principal, channelID uuid.UUID) (module.ToolOffer, Policy, error) {
	pol, err := s.effective(ctx)
	if err != nil || s.sources == nil {
		return module.ToolOffer{}, pol, err
	}
	// One connector that fails takes only its own tools out.
	offer, err := s.sources.Tools(ctx, contextOf(p, channelID))
	if err != nil && len(offer.Tools) == 0 && len(offer.Missing) == 0 {
		return module.ToolOffer{}, pol, err
	}
	offer.Tools = slices.DeleteFunc(slices.Clone(offer.Tools), func(t module.AssistantTool) bool {
		return t.Writes || t.Sends || t.Confirm || len(t.Guards) > 0 || t.Needs != "" && !p.Allows(t.Needs)
	})
	return offer, pol, nil
}

func contextOf(p identity.Principal, channelID uuid.UUID) module.AssistantToolContext {
	return module.AssistantToolContext{PersonID: p.UserID, ChannelID: channelID, KeyID: p.KeyID}
}

// checkSource lets d name a source other than before only when it is a
// released tool the caller is offered themselves.
func (s *Service) checkSource(ctx context.Context, p identity.Principal, d *DataSet, before *Source) error {
	if d.Source == nil {
		return nil
	}
	if before != nil && before.Tool == d.Source.Tool {
		d.Source.Group = before.Group
		if reflect.DeepEqual(before, d.Source) {
			return nil
		}
	}
	offer, pol, err := s.offered(ctx, p, d.ChannelID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(offer.Tools, func(t module.AssistantTool) bool { return t.Name == d.Source.Tool })
	if i < 0 || !slices.Contains(pol.Tools, d.Source.Tool) {
		return fmt.Errorf("%w: source.tool: no reading tool of your connections that the admins released (listDataSetTools)", ErrInvalidInput)
	}
	d.Source.Group = offer.Tools[i].Group
	return nil
}

// sourceState is whether d's tool may be called for p now, with the tool.
// Reading it calls nothing.
func (s *Service) sourceState(ctx context.Context, p identity.Principal, d DataSet) (State, module.AssistantTool, error) {
	offer, pol, err := s.offered(ctx, p, d.ChannelID)
	if err != nil {
		return "", module.AssistantTool{}, err
	}
	if !slices.Contains(pol.Tools, d.Source.Tool) {
		return StateUnavailable, module.AssistantTool{}, nil
	}
	i := slices.IndexFunc(offer.Tools, func(t module.AssistantTool) bool { return t.Name == d.Source.Tool })
	if i < 0 {
		connects := slices.ContainsFunc(offer.Missing, func(m module.MissingTools) bool {
			return m.Group == d.Source.Group && m.Reason == module.MissingNotConnected
		}) || slices.ContainsFunc(offer.Tools, func(t module.AssistantTool) bool { return t.Group == d.Source.Group })
		if connects {
			return StateConnect, module.AssistantTool{}, nil
		}
		return StateUnavailable, module.AssistantTool{}, nil
	}
	now, err := d.Source.fingerprint()
	if err != nil {
		return "", module.AssistantTool{}, err
	}
	agreed, err := s.store.Agreement(ctx, d.ID, p.UserID)
	if err != nil {
		return "", module.AssistantTool{}, err
	}
	if agreed != now {
		return StateAgree, offer.Tools[i], nil
	}
	return StateReady, offer.Tools[i], nil
}

// Agree is the caller's yes that the data set calls tool with arguments,
// and nothing else, with their own connection.
func (s *Service) Agree(ctx context.Context, id uuid.UUID, tool string, arguments map[string]any) (View, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return View{}, err
	}
	d, _, err := s.inChannel(ctx, id)
	if err != nil {
		return View{}, err
	}
	if d.Audience != AudienceOwn {
		return View{}, fmt.Errorf("%w: only a data set of the setting own calls a tool", ErrConflict)
	}
	seen := Source{Tool: tool, Arguments: arguments}
	if err := seen.normalize(); err != nil {
		return View{}, err
	}
	want, err := d.Source.fingerprint()
	if err != nil {
		return View{}, err
	}
	got, err := seen.fingerprint()
	if err != nil {
		return View{}, err
	}
	if got != want {
		return View{}, ErrStale
	}
	if err := s.store.Agree(ctx, id, p.UserID, want, s.now()); err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// callSource calls d's tool for p, who agreed to it, and reads its answer
// into the columns.
func (s *Service) callSource(ctx context.Context, p identity.Principal, d DataSet) ([]Row, error) {
	state, tool, err := s.sourceState(ctx, p, d)
	if err != nil {
		return nil, err
	}
	switch state {
	case StateReady:
	case StateAgree:
		return nil, ErrAgreement
	case StateConnect:
		return nil, ErrConnection
	case StateUnavailable, StateRestricted:
		return nil, fmt.Errorf("%w: the admins do not release its tool", ErrConflict)
	}
	if s.calls != nil {
		ok, _, err := s.calls.Allow(ctx, p.UserID.String())
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w: at most %d calls a minute", ErrTooMany, SourceCallsPerMinute)
		}
	}
	input, err := json.Marshal(d.Source.Arguments, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	res, err := s.sources.Call(ctx, contextOf(p, d.ChannelID), tool.Name, jsontext.Value(input))
	outcome := audit.OutcomeSuccess
	if err != nil {
		outcome = audit.OutcomeFailure
	}
	s.audit.Record(ctx, audit.Entry{
		Action: audit.DataSetSourceCalled, Target: chat.ChannelTarget(d.ChannelID), Actor: p.UserID, KeyID: p.KeyID, Outcome: outcome,
		Details: map[string]string{"dataSetId": d.ID.String(), "tool": tool.Name},
	})
	// What the tool says of the reader's own account is theirs to read.
	if problem, ok := errors.AsType[*module.ToolProblem](err); ok {
		return nil, fmt.Errorf("%w: %s", ErrConflict, problem.Error())
	}
	if err != nil {
		return nil, err
	}
	return d.answered(res.Text, s.now())
}

// answered reads a tool's answer into rows. Its shape is the service's,
// not the caller's: a field that does not fit its column is left empty.
func (d DataSet) answered(text string, at time.Time) ([]Row, error) {
	items, ok := itemsOf([]byte(text), d.Source.Rows)
	if !ok {
		return nil, fmt.Errorf("%w: the tool's answer holds no rows", ErrConflict)
	}
	out := []Row{}
	for _, item := range items[:min(len(items), maxSourceRows)] {
		cells := Cells{}
		for i, c := range d.Columns {
			v := fieldOf(item, c.Name, i)
			if s, isText := v.(string); isText && len(s) > MaxRowBytes {
				v = strings.ToValidUTF8(s[:MaxRowBytes], "")
			}
			cell, err := c.cell(v)
			if err == nil && cell != nil {
				cells[c.Name] = cell
			}
		}
		if len(cells) > 0 {
			out = append(out, Row{ID: uuid.NewV7(), DataSetID: d.ID, Cells: cells, WrittenAt: at})
		}
	}
	return out, nil
}

// itemsOf are the rows of an answer's JSON: the array it is, the one of
// its fields named (any, when it is the only array), or itself as one row.
func itemsOf(answer []byte, field string) ([]any, bool) {
	var v any
	if json.Unmarshal(answer, &v) != nil {
		return nil, false
	}
	if items, ok := v.([]any); ok {
		return items, field == ""
	}
	fields, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	if field != "" {
		items, ok := fields[field].([]any)
		return items, ok
	}
	var found [][]any
	for _, f := range fields {
		if items, ok := f.([]any); ok {
			found = append(found, items)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return []any{fields}, len(found) == 0
}

// fieldOf is a row's value for the column named name, the i-th: by name in
// an object, by place in an array.
func fieldOf(item any, name string, i int) any {
	switch it := item.(type) {
	case map[string]any:
		return it[name]
	case []any:
		if i < len(it) {
			return it[i]
		}
	default:
		if i == 0 {
			return it
		}
	}
	return nil
}
