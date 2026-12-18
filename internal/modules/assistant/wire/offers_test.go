// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// A template's skill part is checked against the Agent Skills format
// before anyone applies it, as an upload would be.
func TestTheServiceChecksSkillsByTheFormat(t *testing.T) {
	s := assistant.NewService(nil, nil, nil, nil, assistant.WithSkillFormat(skillFormat))
	err := s.CheckSkill(map[string][]byte{"SKILL.md": []byte("---\nname: standup\ndescription: Runs a standup.\n---\nAsk.")})
	if err != nil {
		t.Errorf("a skill: %v", err)
	}
	err = s.CheckSkill(map[string][]byte{"README.md": []byte("x")})
	if !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("no SKILL.md: %v", err)
	}
}
