// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"archive/zip"
	"bytes"
	"net/http"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

const notes = "---\nname: release-notes\ndescription: Writes release notes.\n---\nGroup the changes by kind.\n"

func archiveOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range files {
		f, err := w.Create(name)
		if err == nil {
			_, err = f.Write([]byte(content))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestASkillIsUploadedReadApprovedAndChangedThroughTheAPI(t *testing.T) {
	h := newServer(t)
	created := decode[api.SkillDetails](t, do(t, h, http.MethodPost, "/skills", api.SkillUpload{
		Scope: api.AgentScopeOrganization, Files: &[]api.SkillFile{
			{Path: "release-notes/SKILL.md", Content: []byte(notes)}, {Path: "release-notes/references/style.md", Content: []byte("Short.")},
		},
	}), http.StatusCreated)
	s := created.Skill
	if s.Name != "release-notes" || s.Approved || !s.CanApprove || s.Network != api.SkillNetworkOffline ||
		created.Body != "Group the changes by kind.\n" || len(created.Files) != 2 {
		t.Fatalf("created %+v", created)
	}
	path := "/skills/" + s.Id.String()
	file := do(t, h, http.MethodGet, path+"/files?path=references%2Fstyle.md", nil)
	if file.Code != http.StatusOK || file.Body.String() != "Short." {
		t.Errorf("file %d %q", file.Code, file.Body)
	}
	approved := decode[api.SkillDetails](t, do(t, h, http.MethodPost, path+"/approval", api.SkillApproval{Digest: s.Digest}), http.StatusOK)
	if !approved.Skill.Approved || approved.Skill.ApprovedBy == nil {
		t.Errorf("approved %+v", approved.Skill)
	}
	archive := archiveOf(t, map[string]string{"SKILL.md": notes + "Then sort them.\n"})
	changed := decode[api.SkillDetails](t, do(t, h, http.MethodPut, path+"/files", api.SkillFiles{Archive: &archive}), http.StatusOK)
	if changed.Skill.Approved || changed.Skill.Digest == s.Digest || *changed.Skill.ApprovedDigest != s.Digest || len(changed.Files) != 1 {
		t.Errorf("changed %+v", changed.Skill)
	}
	list := decode[api.SkillList](t, do(t, h, http.MethodGet, "/skills?scope=organization", nil), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].Approved {
		t.Errorf("list %+v", list)
	}
	if rec := do(t, h, http.MethodPost, path+"/approval", api.SkillApproval{Digest: s.Digest}); rec.Code != http.StatusConflict {
		t.Errorf("an old digest: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete %d", rec.Code)
	}
}

func TestAnInvalidSkillIsRefusedWithTheReason(t *testing.T) {
	h := newServer(t)
	refused := decode[api.SkillProblem](t, do(t, h, http.MethodPost, "/skills", api.SkillUpload{
		Scope: api.AgentScopePerson, Files: &[]api.SkillFile{{Path: "notes/SKILL.md", Content: []byte(notes)}},
	}), http.StatusUnprocessableEntity)
	if refused.Reason != api.SkillProblemReasonNameMismatch || refused.Where == nil || *refused.Where != "notes" {
		t.Errorf("refused %+v", refused)
	}
	garbage := []byte("not a zip")
	rec := do(t, h, http.MethodPost, "/skills", api.SkillUpload{Scope: api.AgentScopePerson, Archive: &garbage})
	refused = decode[api.SkillProblem](t, rec, http.StatusUnprocessableEntity)
	if refused.Reason != api.SkillProblemReasonArchive {
		t.Errorf("garbage %+v", refused)
	}
	refused = decode[api.SkillProblem](t, do(t, h, http.MethodPost, "/skills", api.SkillUpload{Scope: api.AgentScopePerson}), http.StatusUnprocessableEntity)
	if refused.Reason != api.SkillProblemReasonEmpty {
		t.Errorf("nothing %+v", refused)
	}
}

func TestAnAgentsSkillIsInTheScopeAgent(t *testing.T) {
	h := newServer(t)
	models := decode[api.AssistantModelList](t, do(t, h, http.MethodGet, "/assistant-models", nil), http.StatusOK)
	agent := decode[api.Assistant](t, do(t, h, http.MethodPost, "/assistants", api.AssistantRequest{
		DisplayName: "Release Helper", Owner: api.AssistantOwnerOrganization, Provider: "anthropic", Model: models.Items[0].Id,
	}), http.StatusCreated)
	created := decode[api.SkillDetails](t, do(t, h, http.MethodPost, "/skills", api.SkillUpload{
		Scope: api.AgentScopeAgent, OwnerId: &agent.Id, Files: &[]api.SkillFile{{Path: "release-notes/SKILL.md", Content: []byte(notes)}},
	}), http.StatusCreated)
	if created.Skill.Scope != api.AgentScopeAgent {
		t.Errorf("created in %s", created.Skill.Scope)
	}
	list := decode[api.SkillList](t, do(t, h, http.MethodGet, "/skills?scope=agent&ownerId="+agent.Id.String(), nil), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].Scope != api.AgentScopeAgent {
		t.Errorf("list %+v", list)
	}
}
