// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// skills is the skill format as far as these tests need it: a skill has
// its SKILL.md.
type skills struct{}

func (skills) CheckSkill(files map[string][]byte) error {
	if _, ok := files["SKILL.md"]; !ok {
		return errors.New("skill: noSkillFile")
	}
	return nil
}

func service(t *testing.T, shipped fs.FS) (*templates.Service, error) {
	t.Helper()
	return templates.NewService(templates.Ports{
		Owners:  templatestest.Owners(t, workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}), skills{}),
		Shipped: shipped, Store: &templatestest.Store{}, Audit: templatestest.Audit{},
	})
}

func member() context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
}

// Every shipped template passes validateAgentTemplate, so a broken
// one fails make test.
func TestEveryShippedTemplateIsValid(t *testing.T) {
	s, err := service(t, definitions.FS)
	if err != nil {
		t.Fatal(err)
	}
	list, _, _, err := s.List(member(), nil, 0)
	if err != nil || len(list) == 0 {
		t.Fatalf("shipped %v %v", list, err)
	}
	for _, tpl := range list {
		problems, err := s.Validate(member(), tpl.Definition)
		if err != nil || len(problems) != 0 {
			t.Errorf("%s: %+v %v", tpl.ID, problems, err)
		}
		if len(tpl.Texts) != 3 {
			t.Errorf("%s: texts in %d languages", tpl.ID, len(tpl.Texts))
		}
	}
}

// standup is the shipped daily standup as JSON, for a test to break.
func standup(t *testing.T) string {
	t.Helper()
	s, err := service(t, definitions.FS)
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := s.Get(member(), "daily-standup")
	if err != nil {
		t.Fatal(err)
	}
	return string(tpl.Definition)
}

// A deliberately broken shipped definition stops the module, and the
// owners' checks find what the format alone does not.
func TestABrokenTemplateFails(t *testing.T) {
	broken := fstest.MapFS{"daily-standup.yaml": {Data: []byte("id: daily-standup\nversion: 1\nparts: []\n")}}
	if _, err := service(t, broken); err == nil || !strings.Contains(err.Error(), "daily-standup.yaml") {
		t.Errorf("a broken shipped template: %v", err)
	}
	s, err := service(t, fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	def := standup(t)
	for name, c := range map[string]struct{ from, to, path string }{
		"a workflow's long name": {`"name":"Daily standup"`, `"name":"` + strings.Repeat("a", 81) + `"`, "/definition/parts/2/name"},
		"a wait of two kinds":    {`"kind":"wait",`, `"kind":"wait","minutes":5,`, "/definition/parts/2/definition/steps/1"},
		"instructions too long":  {`"instructions":"You run`, `"instructions":"` + strings.Repeat("a", 20001) + ` You run`, "/definition/parts/0/instructions"},
		"a skill without SKILL.md": {
			`{"channelId":"{{params.channel}}","kind":"membership"}`,
			`{"kind":"skill","files":[{"path":"a.md","content":"a"}]},{"channelId":"{{params.channel}}","kind":"membership"}`,
			"/definition/parts/1/files",
		},
	} {
		raw := strings.Replace(def, c.from, c.to, 1)
		if raw == def {
			t.Fatalf("%s: %q is not in the definition", name, c.from)
		}
		problems, err := s.Validate(member(), []byte(raw))
		if err != nil || len(problems) == 0 || problems[0].Path != c.path {
			t.Errorf("%s: %+v %v", name, problems, err)
		}
	}
}

func TestATemplateNobodyShipsIsNotFound(t *testing.T) {
	s, err := service(t, definitions.FS)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Get(member(), "nothing")
	if !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}
