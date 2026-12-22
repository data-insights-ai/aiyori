// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"io"
	"net/http"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/runfiles"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web/page"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web/searxng"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
	workspaceapi "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles/httpapi"
)

// maxWorkspaceMB bounds AI_WORKSPACE_MAX_MB: every command copies the
// workspace into its sandbox and back.
const maxWorkspaceMB = 200

// workspaceSweepEvery is how often the api deletes the workspaces unused
// for AI_WORKSPACE_TTL.
const workspaceSweepEvery = time.Hour

// workspaceConfig is the assistant workspace's bounds (AI_WORKSPACE_*)
// and the web search backend (AI_WEB_SEARCH_URL), docs/explanation/agent-tools.md#the-workspace.
type workspaceConfig struct {
	bounds    workfiles.Bounds
	searchURL string
}

func loadWorkspaceConfig(env *module.Env) workspaceConfig {
	mb := env.PositiveInt("AI_WORKSPACE_MAX_MB", workfiles.DefaultMaxBytes>>20)
	if mb > maxWorkspaceMB {
		env.Fail(redact.Safef("AI_WORKSPACE_MAX_MB: at most %d", maxWorkspaceMB))
	}
	return workspaceConfig{
		bounds:    workfiles.Bounds{MaxBytes: int64(mb) << 20, TTL: env.Duration("AI_WORKSPACE_TTL", workfiles.DefaultTTL)},
		searchURL: config.Get("AI_WEB_SEARCH_URL", ""),
	}
}

// workspaceChat is chat's parts the workspaces ask: the reply, a
// conversation's file and an answer's new file.
type workspaceChat struct {
	*chat.Service
	files   *files.Service
	answers *answers.Service
}

func (c workspaceChat) Download(ctx context.Context, id uuid.UUID) (chat.Attachment, io.ReadCloser, error) {
	return c.files.Download(ctx, id)
}

func (c workspaceChat) AttachToAnswer(ctx context.Context, replyID uuid.UUID, in chat.Upload) (chat.Attachment, error) {
	return c.answers.AttachToAnswer(ctx, replyID, in)
}

// workspaces are the api's workspaces on the blob store.
func (c workspaceConfig) workspaces(core module.Core, st APIStores) *workfiles.Service {
	return workfiles.NewService(workfiles.Ports{
		Store: st.Workspaces, Blobs: core.Blobs, Runs: st.Runs, Commands: st.Commands, Settings: st.Settings, Grants: st.Grants,
		Chat: workspaceChat{Service: core.Chat, files: core.ChatParts.Files, answers: core.ChatParts.Answers}, People: core.Identity, Detect: http.DetectContentType,
	}, c.bounds)
}

// routes are the workspaces' internal routes on the api.
func (c workspaceConfig) routes(s *workfiles.Service) (http.Handler, []string) {
	return workspaceapi.Handler(s, c.bounds), workspaceapi.Patterns
}

// workClient reaches the routes from the work role; nil without the api.
func (c workspaceConfig) workClient(inputs *runfiles.Client) *workspaceapi.Client {
	base, h := inputs.Internal()
	return workspaceapi.NewClient(base, h, c.bounds)
}

// webTools are web_fetch's fetcher on the work role's egress client and
// web_search's searcher: the provider's own, or the configured backend.
func (c workspaceConfig) webTools(core module.Core, provider *llm.Provider) (tools.WebFetcher, tools.WebSearcher, error) {
	searcher := web.Search{Native: provider, Natively: llm.SearchesNatively}
	switch backend, err := searxng.New(c.searchURL, searchClients(core)); {
	case err != nil:
		return nil, nil, err
	case backend != nil:
		searcher.Backend = backend
	}
	var fetcher tools.WebFetcher
	if core.Egress != nil {
		fetcher = page.NewFetcher(core.Egress.Web())
	}
	return fetcher, searcher, nil
}

// workspaceOf is c as the tools' port; none without the api.
func workspaceOf(c *workspaceapi.Client) tools.Workspace {
	if c == nil {
		return nil
	}
	return c
}

// commandWorkspaces is c as the commands' port; none without the api,
// and every command fails.
func commandWorkspaces(c *workspaceapi.Client) sandbox.Workspaces {
	if c == nil {
		return nil
	}
	return c
}

// searchClients is the egress of the search backend; none without it,
// and a configured backend fails at start.
func searchClients(core module.Core) searxng.Clients {
	if core.Egress == nil {
		return nil
	}
	return core.Egress
}
