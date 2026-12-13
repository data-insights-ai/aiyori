// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback_test

import (
	"regexp"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// An evaluation's question names its asker by ref, as every call does,
// lists that ref in the people part after the cached question, and uses
// two cache breakpoints: the system prompt and the question.
func TestEvaluationCallNamesTheAskerByRef(t *testing.T) {
	ask := feedback.EvaluationAsk{EvaluationID: uuid.NewV7(), AskerID: uuid.NewV7(), Question: "How do I roll back?", At: time.Now()}
	v := feedback.Version{Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: "Be brief."}
	c := feedback.EvaluationCall("Release Helper", v, "", ask, 500)
	if len(c.Messages) != 2 || !c.Messages[0].Cache || c.Messages[1].Cache || c.Cache != runs.CacheShort || len(c.Tools) != 0 {
		t.Fatalf("call %+v", c)
	}
	ref := regexp.MustCompile(`"author":"(p-[0-9a-f]{10})"`).FindStringSubmatch(c.Messages[0].Text)
	if ref == nil || !strings.Contains(c.Messages[1].Text, `"ref":"`+ref[1]+`"`) || !strings.Contains(c.Messages[1].Text, `"people"`) {
		t.Fatalf("question %s, people %s", c.Messages[0].Text, c.Messages[1].Text)
	}
	other := feedback.EvaluationCall("Release Helper", feedback.Version{Provider: "anthropic", Model: "claude-haiku-5"}, "", ask, 500)
	if other.Messages[0].Text != c.Messages[0].Text {
		t.Error("the other side reads another question")
	}
}

// An evaluation answers as the chat would: the organization's
// instructions after Aiyori's rules, before the version's own.
func TestEvaluationCallFollowsTheOrganizationsInstructions(t *testing.T) {
	ask := feedback.EvaluationAsk{EvaluationID: uuid.NewV7(), AskerID: uuid.NewV7(), Question: "How do I roll back?", At: time.Now()}
	v := feedback.Version{Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: "Be brief."}
	system := feedback.EvaluationCall("Release Helper", v, "Never name customers.", ask, 500).System
	rules, org, own := strings.Index(system, "These rules come from Aiyori"), strings.Index(system, "Never name customers."), strings.Index(system, "Be brief.")
	if rules < 0 || org < rules || own < org || !strings.Contains(system, runs.OrganizationHeading) {
		t.Fatalf("system prompt %q", system)
	}
}
