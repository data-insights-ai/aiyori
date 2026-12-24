// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"encoding/json/v2"
	"maps"
	"reflect"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// heard are the payloads of the document.saved events written so far.
func (f team) heard() []map[string]any {
	f.T.Helper()
	var out []map[string]any
	for _, e := range f.Store.Events() {
		if e.Type() != documents.DocumentSaved {
			continue
		}
		raw, err := e.Payload()
		if err != nil || e.Topic() != identity.ServerTopic {
			f.T.Fatalf("event %+v on %s: %v", e, e.Topic(), err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			f.T.Fatal(err)
		}
		out = append(out, payload)
	}
	return out
}

// Modules hear of a version once, with the highest depth of the runs that
// wrote in it, and with the workflow when it alone did.
func TestModulesHearOfAVersionOnceAndWhereItCameFrom(t *testing.T) {
	one, other := uuid.NewV7(), uuid.NewV7()
	for name, c := range map[string]struct {
		causes []documents.Cause
		want   map[string]any
	}{
		"people":               {[]documents.Cause{{}, {}}, nil},
		"one workflow":         {[]documents.Cause{{WorkflowID: one, RunDepth: 1}, {WorkflowID: one}}, map[string]any{"runDepth": 1.0, "workflowId": one.String()}},
		"a first run":          {[]documents.Cause{{WorkflowID: one}}, map[string]any{"runDepth": 0.0, "workflowId": one.String()}},
		"a person after it":    {[]documents.Cause{{WorkflowID: one, RunDepth: 2}, {}}, map[string]any{"runDepth": 2.0}},
		"a person before it":   {[]documents.Cause{{}, {WorkflowID: one, RunDepth: 2}}, map[string]any{"runDepth": 2.0}},
		"another workflow too": {[]documents.Cause{{WorkflowID: one}, {WorkflowID: other, RunDepth: 2}, {WorkflowID: one}}, map[string]any{"runDepth": 2.0}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeam(t)
			d := f.Document(f.ada, f.channel, "Plan")
			for v, cause := range c.causes {
				commit := documentstest.Typing(v, "x")
				commit.Cause = cause
				f.Send(f.ada, d.ID, commit)
			}
			f.Now = f.Now.Add(time.Hour)
			f.saved()
			f.saved()
			want := map[string]any{
				"type": "document.saved", "channelId": f.channel.String(), "documentId": d.ID.String(), "version": float64(len(c.causes)),
			}
			maps.Copy(want, c.want)
			if got := f.heard(); !reflect.DeepEqual(got, []map[string]any{want}) {
				t.Errorf("heard %v, want one %v", got, want)
			}
		})
	}
}

// A version's event speaks of the commits since the one before alone.
func TestAVersionCarriesOnlyItsOwnCauses(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	commit := documentstest.Typing(0, "x")
	commit.Cause = documents.Cause{WorkflowID: uuid.NewV7(), RunDepth: 3}
	f.Send(f.ada, d.ID, commit)
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	f.Send(f.ada, d.ID, documentstest.Typing(1, "y"))
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	got := f.heard()
	if len(got) != 2 || got[0]["runDepth"] != 3.0 || got[1]["version"] != 2.0 || got[1]["runDepth"] != nil || got[1]["workflowId"] != nil {
		t.Errorf("heard %v", got)
	}
}

// A restore tells of the text it replaces, once and by its own causes, also
// when someone writes meanwhile and it starts again; the text it brings
// back is a version of its own later.
func TestARestoreTellsOfTheTextItReplaces(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "first"))
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	workflow := uuid.NewV7()
	written := func(version, depth int, text string) {
		commit := documentstest.Typing(version, text)
		commit.Cause = documents.Cause{WorkflowID: workflow, RunDepth: depth}
		f.Send(f.ben, d.ID, commit)
	}
	written(1, 0, "not ")
	f.BeforeStoring = func() { written(2, 2, "really ") }
	if _, err := f.Service.Restore(f.ada, d.ID, 1); err != nil {
		t.Fatal(err)
	}
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	f.saved()
	event := func(version float64) map[string]any {
		return map[string]any{"type": "document.saved", "channelId": f.channel.String(), "documentId": d.ID.String(), "version": version}
	}
	replaced := event(3)
	replaced["runDepth"], replaced["workflowId"] = 2.0, workflow.String()
	if got, want := f.heard(), []map[string]any{event(1), replaced, event(4)}; !reflect.DeepEqual(got, want) {
		t.Errorf("heard %v, want %v", got, want)
	}
}
