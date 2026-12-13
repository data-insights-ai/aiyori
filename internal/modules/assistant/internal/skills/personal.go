// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// PersonalSkills are a person's own skills with their files, for their
// export (ADR 0016). It checks no caller: compliance exports only the
// caller's own data.
func (s *Service) PersonalSkills(ctx context.Context, userID uuid.UUID) ([]View, error) {
	own, err := s.store.Skills(ctx, ScopePerson, []uuid.UUID{userID})
	if err != nil {
		return nil, err
	}
	out := make([]View, len(own))
	for i, skill := range own {
		files, err := s.store.Files(ctx, skill.ID)
		if err != nil {
			return nil, err
		}
		out[i] = View{Skill: skill, Files: infos(files), Body: Body(files)}
	}
	return out, nil
}

// EraseSkillsOf deletes a deleted person's own skills. Skills they added
// elsewhere stay with their scope and name them by an id that no longer
// resolves, as their messages do.
func (s *Service) EraseSkillsOf(ctx context.Context, userID uuid.UUID) error {
	own, err := s.store.Skills(ctx, ScopePerson, []uuid.UUID{userID})
	if err != nil {
		return fmt.Errorf("read the person's skills: %w", err)
	}
	for _, skill := range own {
		// No screen hears of it: the person's account is going.
		if err := s.store.DeleteSkill(ctx, skill.ID, assistant.Event{}); err != nil {
			return fmt.Errorf("delete skill %s: %w", skill.ID, err)
		}
	}
	return nil
}
