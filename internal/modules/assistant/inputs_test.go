// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// fetcher stands in for the api: it serves the files it holds by id and
// records which run asked.
type fetcher struct {
	mu    sync.Mutex
	files map[uuid.UUID]runs.SandboxFile
	asked []uuid.UUID
}

func (f *fetcher) Input(_ context.Context, runID, file uuid.UUID) (runs.SandboxFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, runID)
	got, ok := f.files[file]
	if !ok {
		return runs.SandboxFile{}, assistant.ErrNotFound
	}
	return got, nil
}

// attached posts ada's message with a file in channel and returns the
// file and the message.
func (s *scripts) attached(channel uuid.UUID, name, content string) (chat.Attachment, chat.MessageView) {
	s.t.Helper()
	att, err := s.chats.Upload(s.ada, channel, chat.Upload{Name: name, ContentType: "text/csv", Body: strings.NewReader(content)})
	if err != nil {
		s.t.Fatal(err)
	}
	m, err := s.chats.Post(s.ada, channel, chat.NewMessage{Markdown: "the table", AttachmentIDs: []uuid.UUID{att.ID}})
	if err != nil {
		s.t.Fatal(err)
	}
	s.inputs.files = map[uuid.UUID]runs.SandboxFile{att.ID: {Path: name, Content: []byte(content)}}
	return att, m
}

func withFiles(call runs.ToolCall, ids ...uuid.UUID) runs.ToolCall {
	files := make([]any, len(ids))
	for i, id := range ids {
		files[i] = id.String()
	}
	call.Input["files"] = files
	return call
}

// A file of the conversation goes into /workspace/input of an offline
// skill's sandbox, fetched for its run; the audit names it by id only.
func TestAScriptGetsTheFilesOfItsConversation(t *testing.T) {
	s := newScripts(t, 2000)
	att, _ := s.attached(s.general, "rows.csv", "a,b\n1,2\n")
	s.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{withFiles(runScript("call-1", "rows.csv"), att.ID)}}, {Pieces: []string{"Done."}}}
	j := s.askIn(s.general, "convert the table")
	s.answer(j)
	if prompt := promptOf(s.writer.Calls()[0]); !strings.Contains(prompt, att.ID.String()) {
		t.Error("the model does not see the file's id")
	}
	s.run()
	specs := s.box.Specs()
	if len(specs) != 1 || len(specs[0].Inputs) != 1 || specs[0].Inputs[0].Path != "rows.csv" || string(specs[0].Inputs[0].Content) != "a,b\n1,2\n" {
		t.Fatalf("specs %+v", specs)
	}
	e, ok := lastEntry(s.audit.Entries(), audit.SkillScriptRun)
	if !ok || e.Details["inputs"] != att.ID.String() || strings.Contains(strings.Join(mapValues(e.Details), " "), "rows.csv") {
		t.Errorf("audit %+v", e)
	}
}

// A file of another conversation, one that does not exist, too many
// files, and a file whose message a rule denies never reach a sandbox.
func TestAScriptGetsNoFileItMayNotHave(t *testing.T) {
	cases := map[string]func(s *scripts) []uuid.UUID{
		"unknown": func(*scripts) []uuid.UUID { return []uuid.UUID{uuid.NewV7()} },
		"too many": func(s *scripts) []uuid.UUID {
			att, _ := s.attached(s.general, "rows.csv", "x")
			ids := make([]uuid.UUID, sandbox.MaxInputs+1)
			for i := range ids {
				ids[i] = att.ID
			}
			return ids
		},
		"denied": func(s *scripts) []uuid.UUID {
			att, m := s.attached(s.general, "rows.csv", "x")
			s.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionDeny, "run_skill_script", "messages/"+m.ID.String())
			return []uuid.UUID{att.ID}
		},
	}
	for name, setUp := range cases {
		s := newScripts(t, 2000)
		ids := setUp(s)
		s.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{withFiles(runScript("call-1"), ids...)}}, {Pieces: []string{"Done."}}}
		s.answer(s.askIn(s.general, name))
		s.run()
		if specs := s.box.Specs(); len(specs) != 0 {
			t.Errorf("%s: ran %+v", name, specs)
		}
	}
}

// The api serves a running run's input only as the person who asked
// reads it now, and only of the run's channel.
func TestTheApiServesAnInputAsThePersonWhoAsked(t *testing.T) {
	person, channel, file := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	files := &files{att: chat.Attachment{ID: file, ChannelID: channel, Size: 3}}
	inputs := sandbox.NewScriptInputs(inputRuns{person: person, channel: channel, file: file}, people{person}, files)
	_, body, err := inputs.Open(t.Context(), uuid.NewV7(), file)
	if err != nil {
		t.Fatal(err)
	}
	_ = body.Close()
	if files.as != person {
		t.Errorf("read as %s, not the person who asked", files.as)
	}
	files.att.ChannelID = uuid.NewV7()
	if _, _, err := inputs.Open(t.Context(), uuid.NewV7(), file); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a file of another channel: %v", err)
	}
	if _, _, err := inputs.Open(t.Context(), uuid.NewV7(), uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("not an input of the run: %v", err)
	}
	gone := sandbox.NewScriptInputs(inputRuns{person: uuid.NewV7(), channel: channel, file: file}, people{person}, files)
	if _, _, err := gone.Open(t.Context(), uuid.NewV7(), file); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a person who is gone: %v", err)
	}
}

type inputRuns struct{ person, channel, file uuid.UUID }

func (r inputRuns) InputOf(_ context.Context, _, file uuid.UUID) (sandbox.RunAsker, error) {
	if file != r.file {
		return sandbox.RunAsker{}, assistant.ErrNotFound
	}
	return sandbox.RunAsker{RequestedBy: r.person, ChannelID: r.channel}, nil
}

type people struct{ known uuid.UUID }

func (p people) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	if userID != p.known {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	return identity.Principal{UserID: userID, Role: identity.RoleMember}, nil
}

type files struct {
	att chat.Attachment
	as  uuid.UUID
}

func (f *files) Download(ctx context.Context, _ uuid.UUID) (chat.Attachment, io.ReadCloser, error) {
	p, _ := identity.PrincipalFrom(ctx)
	f.as = p.UserID
	return f.att, io.NopCloser(strings.NewReader("a,b")), nil
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
