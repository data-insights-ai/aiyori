// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package seed

import (
	"io"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

func newID() types.UUID { return types.UUID(uuid.New()) }

func (f *fakeAPI) workspaceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /api/v1/workspace/settings", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		var change api.WorkspaceSettingsChange
		f.read(r, &change)
		f.mu.Lock()
		f.workspace = *change.Name
		f.mu.Unlock()
		f.reply(w, api.WorkspaceSettings{})
	}))
	mux.HandleFunc("PATCH /api/v1/me/profile", f.keyed(func(w http.ResponseWriter, _ *http.Request) { f.reply(w, api.Profile{}) }))
	mux.HandleFunc("GET /api/v1/groups", f.keyed(func(w http.ResponseWriter, _ *http.Request) { f.reply(w, api.GroupList{Items: f.groups}) }))
	mux.HandleFunc("POST /api/v1/groups", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		var req api.GroupRequest
		f.read(r, &req)
		g := api.Group{Id: newID(), Handle: req.Handle, DisplayName: req.DisplayName, MemberIds: *req.MemberIds}
		f.mu.Lock()
		f.groups = append(f.groups, g)
		f.mu.Unlock()
		f.reply(w, g)
	}))
}

func (f *fakeAPI) chatRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/channels", f.keyed(func(w http.ResponseWriter, _ *http.Request) { f.reply(w, api.ChannelList{Items: f.channels}) }))
	mux.HandleFunc("POST /api/v1/channels", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		var req api.ChannelRequest
		f.read(r, &req)
		c := api.Channel{Id: newID(), Name: &req.Name, Kind: api.ChannelKind(req.Kind)}
		f.mu.Lock()
		f.channels = append(f.channels, c)
		f.mu.Unlock()
		f.reply(w, c)
	}))
	ok := func(w http.ResponseWriter, _ *http.Request) { f.reply(w, api.Member{}) }
	mux.HandleFunc("POST /api/v1/channels/{id}/members", f.keyed(ok))
	mux.HandleFunc("POST /api/v1/channels/{id}/groups", f.keyed(ok))
	mux.HandleFunc("GET /api/v1/channels/{id}/messages", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		f.reply(w, api.MessageList{Items: f.messages[r.PathValue("id")]})
	}))
	mux.HandleFunc("POST /api/v1/channels/{id}/messages", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		var req api.NewMessage
		f.read(r, &req)
		m := api.Message{Id: newID(), Markdown: req.Markdown, ThreadRootId: req.ThreadRootId}
		if req.AttachmentIds != nil {
			for _, id := range *req.AttachmentIds {
				m.Attachments = append(m.Attachments, api.Attachment{Id: id})
			}
		}
		f.mu.Lock()
		f.messages[r.PathValue("id")] = append(f.messages[r.PathValue("id")], m)
		f.mu.Unlock()
		f.reply(w, m)
	}))
	mux.HandleFunc("POST /api/v1/channels/{id}/attachments", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if len(data) == 0 || r.URL.Query().Get("name") == "" {
			http.Error(w, "an upload needs a file and its name", http.StatusBadRequest)
			return
		}
		f.reply(w, api.Attachment{Id: newID(), Name: r.URL.Query().Get("name")})
	}))
}

func (f *fakeAPI) assistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/agents", f.keyed(func(w http.ResponseWriter, _ *http.Request) { f.reply(w, api.AgentList{Items: f.assistants}) }))
	mux.HandleFunc("GET /api/v1/assistant-models", f.keyed(func(w http.ResponseWriter, _ *http.Request) {
		f.reply(w, api.AssistantModelList{Items: []api.AssistantModel{
			{Provider: "anthropic", Id: "unkeyed", Priced: true},
			{Provider: "scripted", Id: "scripted-assistant", Keyed: true, Priced: true},
		}})
	}))
	mux.HandleFunc("POST /api/v1/agents", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		var req api.AgentRequest
		f.read(r, &req)
		if req.Runtime != api.AgentRuntimeHosted || req.Hosted == nil || req.Hosted.Model != "scripted-assistant" {
			http.Error(w, "a model without a key", http.StatusBadRequest)
			return
		}
		a := api.Agent{Id: newID(), DisplayName: req.DisplayName, Runtime: api.AgentRuntimeHosted}
		f.mu.Lock()
		f.assistants = append(f.assistants, a)
		f.mu.Unlock()
		f.reply(w, a)
	}))
	mux.HandleFunc("GET /api/v1/skills", f.keyed(func(w http.ResponseWriter, _ *http.Request) { f.reply(w, api.SkillList{Items: f.skills}) }))
	mux.HandleFunc("POST /api/v1/skills", f.keyed(func(w http.ResponseWriter, _ *http.Request) {
		s := api.Skill{Id: newID(), Name: "meeting-notes", Digest: "d1"}
		f.mu.Lock()
		f.skills = append(f.skills, s)
		f.mu.Unlock()
		f.reply(w, s)
	}))
	mux.HandleFunc("POST /api/v1/skills/{id}/approval", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		var req api.SkillApproval
		f.read(r, &req)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.skills[0].Approved = req.Digest == f.skills[0].Digest
		f.reply(w, f.skills[0])
	}))
	mux.HandleFunc("GET /api/v1/assistant-hooks", f.keyed(func(w http.ResponseWriter, _ *http.Request) {
		f.reply(w, api.AssistantHookList{Items: f.hooks})
	}))
	mux.HandleFunc("POST /api/v1/assistant-hooks", f.keyed(func(w http.ResponseWriter, r *http.Request) {
		var req api.AssistantHookRequest
		f.read(r, &req)
		h := api.AssistantHook{Id: newID(), Name: req.Name, Action: req.Action, Tools: *req.Tools}
		f.mu.Lock()
		f.hooks = append(f.hooks, h)
		f.mu.Unlock()
		f.reply(w, h)
	}))
}
