// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

// The chat mock's memory of messages with buttons and forms and their
// answers, beside chatState.ts; forms.ts answers from it.

type Interaction = components['schemas']['Interaction'];
type Answer = components['schemas']['InteractionAnswer'];
export type NewInteraction = components['schemas']['NewInteraction'];
type NewPoll = components['schemas']['NewPoll'];
type Poll = components['schemas']['Poll'];

interface Form {
  ui: Interaction['ui'];
  people: string[];
  perPerson: boolean;
  closedAt?: string;
  /** Oldest first, one per person. */
  answers: Answer[];
  /** Set when the message is a poll, whose form is derived from it. */
  poll?: Omit<Poll, 'options' | 'voters' | 'myChoice' | 'canChange'>;
}

/** Stores a poll as the server does: a form of one choice of the options,
 * valued by their positions from "1", and a button that votes. */
export function addPoll(messageId: string, question: string, p: NewPoll) {
  forms.set(messageId, {
    ui: {
      components: [
        { id: 'root', component: 'Column', children: ['choice', 'vote'] },
        {
          id: 'choice',
          component: 'ChoicePicker',
          label: question.split('\n')[0]?.slice(0, 80) ?? '',
          name: 'choice',
          options: p.options.map((label, i) => ({ value: String(i + 1), label })),
          multiple: p.multiple ?? false,
          required: true,
        },
        { id: 'vote', component: 'Button', label: 'Vote', action: 'vote', variant: 'primary' },
      ],
    },
    people: [],
    perPerson: true,
    answers: [],
    poll: {
      multiple: p.multiple ?? false,
      votes: p.votes ?? 'changeable',
      ballot: p.ballot ?? 'open',
      recordsDecision: p.recordsDecision ?? true,
      ...(p.closesAt ? { closesAt: p.closesAt } : {}),
      ...(p.remindAt ? { remindAt: p.remindAt } : {}),
    },
  });
}

/** The poll of a form with its counts and the caller's choice; `may` is
 * whether the caller may answer the open form. */
function pollView(f: Form, mine: Answer | undefined, may: boolean): Poll | undefined {
  if (!f.poll) return undefined;
  const choice = f.ui.components.find((c) => c.name === 'choice');
  const chosen = (a: Answer) => a.values.choice?.selected ?? [];
  return {
    ...f.poll,
    voters: f.answers.length,
    canChange: may && mine !== undefined && f.poll.votes === 'changeable',
    options: (choice?.options ?? []).map((o) => ({
      ...o,
      votes: f.answers.filter((a) => chosen(a).includes(o.value)).length,
    })),
    ...(mine ? { myChoice: chosen(mine) } : {}),
  };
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
  const may =
    member && f.closedAt === undefined && (f.people.length === 0 || f.people.includes(me));
  const poll = pollView(f, mine, may);
  return {
    ui: f.ui,
    people: f.people,
    perPerson: f.perPerson,
    answerCount: f.answers.length,
    canAnswer: may && !mine,
    ...(poll ? { poll } : {}),
    ...(f.closedAt === undefined ? {} : { closedAt: f.closedAt }),
    ...(last
      ? { lastAnswer: { userId: last.userId, action: last.action, answeredAt: last.answeredAt } }
      : {}),
    ...(mine ? { myAnswer: mine } : {}),
  };
}

/** Stores an answer and closes a form of one answer; false when it takes
 * none from userId. With replace, it replaces their vote on a changeable
 * poll. */
export function answerForm(messageId: string, answer: Answer, replace = false): boolean {
  const f = forms.get(messageId);
  if (!f || f.closedAt !== undefined) return false;
  if (replace && f.poll?.votes !== 'changeable') return false;
  const earlier = f.answers.findIndex((a) => a.userId === answer.userId);
  if (earlier >= 0 && !replace) return false;
  if (!f.ui.components.some((c) => c.component === 'Button' && c.action === answer.action))
    return false;
  if (earlier >= 0) f.answers.splice(earlier, 1);
  f.answers.push(answer);
  if (!f.perPerson) f.closedAt = answer.answeredAt;
  return true;
}
