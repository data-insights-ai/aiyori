// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// The environment a script that may read its run's channel gets, in its
// one command only (docs/explanation/agent-tools.md): where Aiyori's API is, its MCP server at
// /api/v1/mcp, and the run's key.
const (
	EnvURL = "AIYORI_URL"
	EnvKey = "AIYORI_API_KEY"
)

// keyLeftOut stands for the run's key in what a script wrote, which the
// model reads.
const keyLeftOut = "[the run's key]"

// KeyRun is a running run whose person agreed that its script reads the
// run's channel: who asked, where, and the script's time limit.
type KeyRun struct {
	RequestedBy uuid.UUID
	// KeyID is the API key they asked with, zero for a browser session:
	// the run's key reads no more than it (ADR 0009).
	KeyID     uuid.UUID
	ChannelID uuid.UUID
	Timeout   time.Duration
}

// KeyRuns find a running run that got the person's yes; ErrNotFound for
// any other. internal/modules/assistant/internal/postgres implements it for the api.
type KeyRuns interface {
	KeyRun(ctx context.Context, runID uuid.UUID) (KeyRun, error)
}

// KeyIssuer makes and deletes the keys of runs; the identity service
// answers it.
type KeyIssuer interface {
	IssueRunKey(ctx context.Context, r serviceaccounts.RunKey) (identity.IssuedAPIKey, error)
	DeleteRunKey(ctx context.Context, runID uuid.UUID) error
}

// ScriptKeys serves the api's internal routes that give a running script
// the key of its run and delete it (docs/explanation/agent-tools.md): only a run whose person
// said yes, only while it runs, the key read-only, limited to the run's
// channel and ending with the run at the latest.
type ScriptKeys struct {
	runs KeyRuns
	keys KeyIssuer
	now  func() time.Time
}

// NewScriptKeys returns the service of runs' keys; now is time.Now when
// nil.
func NewScriptKeys(runs KeyRuns, keys KeyIssuer, now func() time.Time) *ScriptKeys {
	if now == nil {
		now = time.Now
	}
	return &ScriptKeys{runs: runs, keys: keys, now: now}
}

// Issue makes the key of the running run runID and returns its token: it
// ends when the script's time and its sandbox's setup are up, the latest
// the run can end. Any other run, or a person who no longer reads the
// channel, is ErrNotFound.
func (s *ScriptKeys) Issue(ctx context.Context, runID uuid.UUID) (string, error) {
	run, err := s.runs.KeyRun(ctx, runID)
	if err != nil {
		return "", err
	}
	issued, err := s.keys.IssueRunKey(ctx, serviceaccounts.RunKey{
		RunID: runID, PersonID: run.RequestedBy, AskerKeyID: run.KeyID, ChannelID: run.ChannelID, ExpiresAt: s.now().Add(run.Timeout + SandboxSetup),
	})
	if errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrInvalidInput) {
		return "", assistant.ErrNotFound
	}
	return issued.Token, err
}

// Delete deletes the run's key, if it has one.
func (s *ScriptKeys) Delete(ctx context.Context, runID uuid.UUID) error {
	return s.keys.DeleteRunKey(ctx, runID)
}

// RunKeys get and delete a run's key from the api, which checks the run
// (ScriptKeys); internal/app implements it over mutual TLS.
type RunKeys interface {
	Issue(ctx context.Context, runID uuid.UUID) (string, error)
	Delete(ctx context.Context, runID uuid.UUID) error
}

// access is what a run that may read its channel gets: the environment of
// its command, the proxy credential that lets it reach Aiyori's own
// address, and the secrets to cut out of its output.
type access struct {
	env     map[string]string
	proxy   string
	secrets []string
}

// key gets the run's key and proxy credential, when the person agreed
// (run.API()); none otherwise. Both end when the run ends at the latest.
func (s *ScriptRunner) key(ctx context.Context, run SandboxRun) (access, error) {
	if !run.API() {
		return access{}, nil
	}
	if s.keys == nil || s.proxy == nil || s.public == "" {
		return access{}, errors.New("no api or proxy credential for the run's key")
	}
	token, err := s.keys.Issue(ctx, run.ID)
	if err != nil {
		return access{}, err
	}
	credential := s.proxy.Credential(run.ID, s.now().Add(run.Resources.Timeout+SandboxSetup))
	// A script that prints its proxy request shows the credential as its
	// Proxy-Authorization header.
	secrets := []string{token, credential, base64.StdEncoding.EncodeToString([]byte(credential))}
	if _, secret, ok := strings.CutLast(token, "_"); ok && len(secret) > 8 {
		secrets = append(secrets, secret)
	}
	if _, password, ok := strings.Cut(credential, ":"); ok {
		secrets = append(secrets, password)
	}
	return access{env: map[string]string{EnvURL: s.public, EnvKey: token}, proxy: credential, secrets: secrets}, nil
}

// ProxyCredentials sign the credential a run's script sends
// sandbox-proxy to reach Aiyori's own address, valid until until;
// internal/modules/assistant/internal/sandbox/proxy answers it with the secret both share.
type ProxyCredentials interface {
	Credential(runID uuid.UUID, until time.Time) string
}

// dropKey deletes the run's key once it ended. A failure is left to the
// api's sweep, which deletes it once its time is up.
func (s *ScriptRunner) dropKey(ctx context.Context, run SandboxRun) {
	if run.API() && s.keys != nil {
		_ = s.keys.Delete(context.WithoutCancel(ctx), run.ID)
	}
}

// withoutKey leaves the run's key and proxy credential, whole and their
// secrets alone, out of what the script wrote, also in the encodings a
// script prints them in without meaning to (keyForms): the model reads
// the output, and never these.
func withoutKey(output string, secrets []string) string {
	for _, s := range secrets {
		if s == "" {
			continue
		}
		for _, form := range []string{s, url.QueryEscape(s), url.PathEscape(s)} {
			output = strings.ReplaceAll(output, form, keyLeftOut)
		}
		for _, re := range keyForms([]byte(s)) {
			output = re.ReplaceAllLiteralString(output, keyLeftOut)
		}
	}
	return output
}
