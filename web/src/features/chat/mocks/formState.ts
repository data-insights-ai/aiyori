// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

// The chat mock's memory of messages with buttons and forms and their
// answers, beside chatState.ts; forms.ts answers from it.

type Interaction = components['schemas']['Interaction'];
type Answer = components['schemas']['InteractionAnswer'];
export type NewInteraction = components['schemas']['NewInteraction'];

interface Form {
  ui: Interaction['ui'];
  people: string[];
  perPerson: boolean;
  closedAt?: string;
  /** Oldest first, one per person. */
  answers: Answer[];
}

export const forms = new Map<string, Form>();

export function resetForms() {
  forms.clear();
}

export function addForm(messageId: string, n: NewInteraction) {
  forms.set(messageId, {
    ui: n.ui,
    people: n.people ?? [],
    perPerson: n.perPerson ?? false,
    answers: [],
  });
}

/** A message's form as the server shows it to `me`, who may post there
 * when `member`. */
export function formView(messageId: string, me: string, member: boolean): Interaction | undefined {
  const f = forms.get(messageId);
  if (!f) return undefined;
  const mine = f.answers.find((a) => a.userId === me);
  const last = f.answers.at(-1);
  const open = f.closedAt === undefined;
  return {
    ui: f.ui,
    people: f.people,
    perPerson: f.perPerson,
    answerCount: f.answers.length,
    canAnswer: member && open && !mine && (f.people.length === 0 || f.people.includes(me)),
    ...(f.closedAt === undefined ? {} : { closedAt: f.closedAt }),
    ...(last
      ? { lastAnswer: { userId: last.userId, action: last.action, answeredAt: last.answeredAt } }
      : {}),
    ...(mine ? { myAnswer: mine } : {}),
  };
}

/** Stores an answer and closes a form of one answer; false when it takes
 * none from userId. */
export function answerForm(messageId: string, answer: Answer): boolean {
  const f = forms.get(messageId);
  if (!f || f.closedAt !== undefined || f.answers.some((a) => a.userId === answer.userId))
    return false;
  if (!f.ui.components.some((c) => c.component === 'Button' && c.action === answer.action))
    return false;
  f.answers.push(answer);
  if (!f.perPerson) f.closedAt = answer.answeredAt;
  return true;
}
