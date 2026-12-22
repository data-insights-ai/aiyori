// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// source offers its tools of group; with err it fails, having tried to
// serve group when tried.
type source struct {
	group string
	err   error
	tried bool
}

func (s source) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	switch {
	case s.err != nil && s.tried:
		return module.Failed(s.group, s.err)
	case s.err != nil:
		return module.ToolOffer{}, s.err
	}
	return module.ToolOffer{Tools: []module.AssistantTool{{Name: s.group + "_read", Group: s.group}}}, nil
}

func (source) Call(context.Context, module.AssistantToolContext, string, jsontext.Value) (module.ToolResult, error) {
	return module.ToolResult{}, module.ErrUnknownTool
}

// A source that fails takes out its own tools alone: the person's mail
// stays when the calendar or the documents fail, and the errors come back
// for the log. The run misses as failed only a group a source tried to
// serve: a source that failed before it knew whether it serves the run is
// missed by nobody.
func TestAFailingSourceDropsOnlyItsOwnTools(t *testing.T) {
	calendarDown, documentsDown := errors.New("calendar down"), errors.New("documents down")
	sources := module.AssistantToolSources{
		source{group: module.ToolGroupCalendar, err: calendarDown, tried: true},
		source{group: module.ToolGroupDocuments, err: documentsDown},
		source{group: module.ToolGroupMail},
	}
	offer, err := sources.Tools(t.Context(), module.AssistantToolContext{})
	if !errors.Is(err, calendarDown) || !errors.Is(err, documentsDown) || len(offer.Tools) != 1 || offer.Tools[0].Name != "mail_read" {
		t.Fatalf("offer %+v, %v", offer, err)
	}
	if len(offer.Missing) != 1 || offer.Missing[0] != (module.MissingTools{Group: module.ToolGroupCalendar, Reason: module.MissingFailed}) {
		t.Fatalf("missing %+v", offer.Missing)
	}
}

// A channel input is the channel's id or <#id>, anything else no channel.
func TestAChannelInputIsAnIdOrAReference(t *testing.T) {
	id := uuid.NewV7()
	for _, raw := range []string{id.String(), "<#" + id.String() + ">"} {
		got, err := module.ChannelInput(raw)
		if err != nil || got != id {
			t.Errorf("%q: %v %v", raw, got, err)
		}
	}
	_, err := module.ChannelInput("#general")
	if err == nil {
		t.Error("a name read as a channel")
	}
}
