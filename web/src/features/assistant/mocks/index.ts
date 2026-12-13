// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assistants' part of the mock server: assistants, the organization's
// instructions, feedback, translations, draft revisions, command answers,
// billing, hooks, event rules, answers, skills and their proposals,
// summaries and what assistants do later.
import { answerPreviewHandlers, resetAnswerPreviewMock } from './answerPreviews';
import { answerStopHandlers, resetAnswerMock } from './answers';
import { assistantTaskHandlers, resetAssistantTaskMock } from './assistantTasks';
import { assistantHandlers } from './assistants';
import { billingHandlers } from './billing';
import { capabilityHandlers } from './capabilities';
import { commandAnswerHandlers, resetCommandAnswerMock } from './commandAnswers';
import { draftRevisionHandlers } from './draftRevisions';
import { eventRuleHandlers, resetEventRuleMock } from './eventRules';
import { feedbackHandlers, resetFeedbackMock } from './feedback';
import { hookHandlers, resetHookMock } from './hooks';
import { resetTrustMock, trustHandlers } from './trust';
import { instructionsHandlers, resetInstructionsMock } from './instructions';
import { skillHandlers } from './skills';
import { resetSkillProposalMock, skillProposalHandlers } from './skillProposals';
import { summaryHandlers } from './summaries';
import { translationHandlers } from './translations';

export const handlers = [
  ...assistantHandlers,
  ...capabilityHandlers,
  ...feedbackHandlers,
  ...translationHandlers,
  ...draftRevisionHandlers,
  ...commandAnswerHandlers,
  ...billingHandlers,
  ...instructionsHandlers,
  ...hookHandlers,
  ...trustHandlers,
  ...eventRuleHandlers,
  ...answerStopHandlers,
  ...answerPreviewHandlers,
  ...skillHandlers,
  ...skillProposalHandlers,
  ...summaryHandlers,
  ...assistantTaskHandlers,
];

/** Resets the state after each test. */
export function reset() {
  resetAnswerMock();
  resetAnswerPreviewMock();
  resetCommandAnswerMock();
  resetHookMock();
  resetTrustMock();
  resetInstructionsMock();
  resetEventRuleMock();
  resetFeedbackMock();
  resetAssistantTaskMock();
  resetSkillProposalMock();
}
