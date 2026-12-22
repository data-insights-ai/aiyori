// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"

// skillFormat is the Agent Skills format the service's CheckSkill holds
// files to (assistant.WithSkillFormat): the root cannot reach skills,
// which builds on it. The templates module checks a skill part with it
// before anyone applies it (docs/explanation/templates.md).
func skillFormat(files map[string][]byte) error {
	list := make([]skills.File, 0, len(files))
	for path, content := range files {
		list = append(list, skills.File{Path: path, Content: content})
	}
	_, _, err := skills.Parse(list)
	return err
}
