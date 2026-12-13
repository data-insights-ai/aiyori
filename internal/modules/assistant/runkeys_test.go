// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// runKeys is a fake of the api's keys of runs: it makes one per run and
// records which it deleted.
type runKeys struct {
	mu      sync.Mutex
	issued  map[uuid.UUID]string
	deleted []uuid.UUID
	err     error
}

func (k *runKeys) Issue(_ context.Context, runID uuid.UUID) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.issued == nil {
		k.issued = map[uuid.UUID]string{}
	}
	token := "aiyori_" + runID.String() + "_s3cretpart0123456789"
	k.issued[runID] = token
	if k.err != nil {
		// The api made the key, but its answer was lost.
		return "", k.err
	}
	return token, nil
}

func (k *runKeys) Delete(_ context.Context, runID uuid.UUID) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.deleted = append(k.deleted, runID)
	return nil
}

// proxyCredentials signs runs' proxy credentials without a secret.
type proxyCredentials struct{}

func (proxyCredentials) Credential(runID uuid.UUID, until time.Time) string {
	return "run:" + runID.String() + ".proxysecret" + until.Format("150405")
}

// reading adds an approved internet skill whose script reads the run's
// channel through the API, and a runner that gets runs' keys from keys.
func (s *scripts) reading(keys *runKeys) {
	s.t.Helper()
	v, err := s.skills.(*skills.Service).Create(s.admin, skills.NewSkill{Scope: skills.ScopeOrganization, Files: []skills.File{
		{Path: "SKILL.md", Content: []byte("---\nname: digest\ndescription: Digests a month of the channel.\n" +
			"metadata:\n  network: internet\n  api: read\n---\nRun scripts/digest.py.")},
		{Path: "scripts/digest.py", Content: []byte("print('read')\n")},
	}})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.skills.(*skills.Service).Approve(s.admin, v.ID, v.Digest); err != nil {
		s.t.Fatal(err)
	}
	s.runner = sandbox.NewScriptRunner(sandbox.ScriptRunnerPorts{
		Runs: s.runs, Sandbox: s.box, Skills: s.skills, Chat: s.chats, Audit: s.audit, Now: func() time.Time { return s.now },
		Keys: keys, Proxy: proxyCredentials{}, PublicURL: "https://chat.example.org",
	}, s.sandbox)
}

// askingToRead has the model call the reading skill's script; the answer
// waits for the person, who is asked whether it may read the channel.
func (s *scripts) askingToRead() (chat.AnswerJob, runs.Confirmation) {
	s.t.Helper()
	j := s.askIn(s.general, "digest the month")
	s.writer.Rounds = append(s.writer.Rounds, assistanttest.Round{Calls: []runs.ToolCall{{
		ID: "call-digest", Name: "run_skill_script", Input: map[string]any{"name": "digest", "script": "scripts/digest.py"},
	}}})
	s.answer(j)
	if got := s.reply(j).Answer; got.State != chat.AnswerWaiting || got.WaitingFor != chat.WaitingConfirmation {
		s.t.Fatalf("answer %+v, want it to wait for the person", got)
	}
	c, err := s.rules.Latest(s.t.Context(), j.ReplyID)
	if err != nil || !c.ReadsChannel || c.Kind != runs.ConfirmationPerson {
		s.t.Fatalf("confirmation %+v (%v), want one that asks to read the channel", c, err)
	}
	return j, c
}

// decideAndRun decides c, resumes the answer, runs its script and resumes
// the answer with what the script wrote.
func (s *scripts) decideAndRun(c runs.Confirmation, readChannel bool) {
	s.t.Helper()
	if _, err := s.decider().Decide(s.ada, c.ID, c.Call.Hash(), true, readChannel, nil); err != nil {
		s.t.Fatal(err)
	}
	for _, resume := range s.rules.Resumed() {
		s.answer(resume)
	}
	s.run()
	for _, resume := range s.rules.Resumed() {
		s.answer(resume)
	}
}

// With the person's yes, the script's one command gets the run's key and
// where to use it; the model never reads the key, the audit names no key,
// and the key is deleted when the run ends.
func TestAScriptWithThePersonsYesGetsTheRunsKeyInItsCommandAlone(t *testing.T) {
	s := newScripts(t, 2000)
	keys := &runKeys{}
	s.reading(keys)
	_, c := s.askingToRead()
	s.box.Result = sandbox.SandboxResult{Output: "leaked? "}
	s.box.Echo, s.box.EchoProxy = sandbox.EnvKey, true
	s.decideAndRun(c, true)
	specs := s.box.Specs()
	if len(specs) != 1 {
		t.Fatalf("%d runs", len(specs))
	}
	var token string
	for _, tk := range keys.issued {
		token = tk
	}
	spec := specs[0]
	if spec.Env[sandbox.EnvKey] != token || token == "" || spec.Env[sandbox.EnvURL] != "https://chat.example.org" ||
		spec.Network != "internet" || !strings.HasPrefix(spec.ProxyAuth, "run:") {
		t.Errorf("the command's environment %+v", spec.Env)
	}
	if len(keys.deleted) != 1 {
		t.Errorf("deleted %v, want the run's key once it ended", keys.deleted)
	}
	s.neverShows(token)
	s.neverShows(specs[0].ProxyAuth)
	// The script printed the Proxy-Authorization header its client sends.
	s.neverShows(base64.StdEncoding.EncodeToString([]byte(specs[0].ProxyAuth)))
	if e, ok := lastEntry(s.audit.Entries(), audit.SkillScriptRun); !ok || e.Details["api"] != "true" {
		t.Errorf("the run's entry %+v", e)
	}
	if e, ok := lastEntry(s.audit.Entries(), audit.AssistantConfirmed); !ok || e.Details["readChannel"] != "true" {
		t.Errorf("the decision's entry %+v", e)
	}
}

// neverShows checks that neither the model nor the audit saw token or
// its secret.
func (s *scripts) neverShows(token string) {
	s.t.Helper()
	secret := token[strings.LastIndexAny(token, "_:")+1:]
	var seen []string
	for _, call := range s.writer.Calls() {
		for _, turn := range call.Turns {
			for _, r := range turn.Results {
				seen = append(seen, r.Content)
			}
		}
	}
	for _, e := range s.audit.Entries() {
		seen = append(seen, slices.Collect(maps.Values(e.Details))...)
	}
	for _, text := range seen {
		if strings.Contains(text, secret) {
			s.t.Errorf("the key shows in %q", text)
		}
	}
}

// Without the person's yes to reading, the script runs without a key.
func TestAScriptWithoutThePersonsYesGetsNoKey(t *testing.T) {
	s := newScripts(t, 2000)
	keys := &runKeys{}
	s.reading(keys)
	_, c := s.askingToRead()
	s.decideAndRun(c, false)
	specs := s.box.Specs()
	if len(specs) != 1 || specs[0].Env != nil || len(keys.issued) != 0 {
		t.Errorf("specs %+v, keys %v; want one run without a key", specs, keys.issued)
	}
}

// A yes to reading counts only for a confirmed call that asks for it.
func TestReadingIsGrantedOnlyWithAConfirmationThatAsksForIt(t *testing.T) {
	s := newScripts(t, 2000)
	s.reading(&runKeys{})
	_, c := s.askingToRead()
	if _, err := s.decider().Decide(s.ada, c.ID, c.Call.Hash(), false, true, nil); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("a refusal that grants reading: %v, want ErrInvalidInput", err)
	}
	_, plain := s.waitingForPlainConfirmation()
	if _, err := s.decider().Decide(s.ada, plain.ID, plain.Call.Hash(), true, true, nil); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("reading granted to a call that does not ask: %v, want ErrInvalidInput", err)
	}
}

// waitingForPlainConfirmation has a rule ask to confirm the script of the
// skill that reads nothing.
func (s *scripts) waitingForPlainConfirmation() (chat.AnswerJob, runs.Confirmation) {
	s.t.Helper()
	s.rule("organization", uuid.UUID{}, "confirm", "run_skill_script")
	j := s.askIn(s.general, "convert")
	s.writer.Rounds = append(s.writer.Rounds, assistanttest.Round{Calls: []runs.ToolCall{runScript("call-plain")}})
	s.answer(j)
	c, err := s.rules.Latest(s.t.Context(), j.ReplyID)
	if err != nil || c.ReadsChannel {
		s.t.Fatalf("confirmation %+v (%v)", c, err)
	}
	return j, c
}

// A run whose key's answer was lost fails without running and deletes
// the key the api may have made; a retried run, which may have made one,
// deletes it.
func TestARunWithoutItsKeyFailsAndARetryDeletesIt(t *testing.T) {
	s := newScripts(t, 2000)
	keys := &runKeys{err: errors.New("api gone")}
	s.reading(keys)
	_, c := s.askingToRead()
	s.decideAndRun(c, true)
	if len(s.box.Specs()) != 0 {
		t.Error("the script ran without its key")
	}
	if e, _ := lastEntry(s.audit.Entries(), audit.SkillScriptRun); e.Details["ended"] != "failed" {
		t.Errorf("the run's entry %+v", e)
	}
	if len(keys.issued) != 1 || len(keys.deleted) != 1 {
		t.Errorf("issued %v, deleted %v; want the lost key deleted", keys.issued, keys.deleted)
	}
	s2 := newScripts(t, 2000)
	keys2 := &runKeys{}
	s2.reading(keys2)
	_, c2 := s2.askingToRead()
	if _, err := s2.decider().Decide(s2.ada, c2.ID, c2.Call.Hash(), true, true, nil); err != nil {
		t.Fatal(err)
	}
	for _, resume := range s2.rules.Resumed() {
		s2.answer(resume)
	}
	id := s2.runs.Started()[0]
	if err := s2.runner.Run(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
	if len(keys2.deleted) != 1 || keys2.deleted[0] != id {
		t.Errorf("deleted %v, want the retried run's key", keys2.deleted)
	}
}

// The api makes a key only for a running run whose person agreed: read
// scopes, the run's channel, ending with the script's time and setup.
func TestTheAPIMakesARunsKeyOnlyForARunThatGotTheYes(t *testing.T) {
	run, person, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	issuer := &issuer{}
	keys := sandbox.NewScriptKeys(keyRuns{run: {RequestedBy: person, ChannelID: channel, Timeout: time.Minute}}, issuer, func() time.Time { return now })
	token, err := keys.Issue(t.Context(), run)
	if err != nil || token != "aiyori_x_y" {
		t.Fatalf("token %q, %v", token, err)
	}
	want := serviceaccounts.RunKey{RunID: run, PersonID: person, ChannelID: channel, ExpiresAt: now.Add(time.Minute + sandbox.SandboxSetup)}
	if issuer.got != want {
		t.Errorf("asked for %+v, want %+v", issuer.got, want)
	}
	if _, err := keys.Issue(t.Context(), uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("another run: %v, want ErrNotFound", err)
	}
	issuer.err = identity.ErrInvalidInput
	if _, err := keys.Issue(t.Context(), run); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a person who no longer reads the channel: %v, want ErrNotFound", err)
	}
}

type keyRuns map[uuid.UUID]sandbox.KeyRun

func (k keyRuns) KeyRun(_ context.Context, id uuid.UUID) (sandbox.KeyRun, error) {
	r, ok := k[id]
	if !ok {
		return sandbox.KeyRun{}, assistant.ErrNotFound
	}
	return r, nil
}

type issuer struct {
	got serviceaccounts.RunKey
	err error
}

func (i *issuer) IssueRunKey(_ context.Context, r serviceaccounts.RunKey) (identity.IssuedAPIKey, error) {
	i.got = r
	return identity.IssuedAPIKey{Token: "aiyori_x_y"}, i.err
}

func (*issuer) DeleteRunKey(context.Context, uuid.UUID) error { return nil }
