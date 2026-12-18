// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockMe } from '../../identity/mocks/identity';
import { mockPollRules } from '../../workspace/mocks/workspace';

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
  /** Oldest first, one per person. The server keeps none for an
   * anonymous poll; the mock keeps them but shows only what closing does. */
  answers: Answer[];
  /** Set when the message is a poll, whose form is derived from it. */
  poll?: Omit<
    Poll,
    'options' | 'voters' | 'voted' | 'myChoice' | 'canChange' | 'countsShown' | 'linkable'
  >;
}

/** An anonymous poll shows no count until it closes, and then only from
 * this many voters on, as the server (chat.CountsFrom). */
const countsFrom = 3;

/** Why the server refuses a message's poll, as polls.Prepare: only who may
 * create polls posts one, with a question, never beside a form, and 2 to
 * the workspace's most options, each once and none blank. */
export function pollRefusal(body: components['schemas']['NewMessage']): 403 | 422 | undefined {
  if (!body.poll) return undefined;
  const rules = mockPollRules();
  if (rules.pollCreation === 'admins' && mockMe().role !== 'admin') return 403;
  const options = body.poll.options.map((o) => o.trim());
  const each = new Set(options).size === options.length && !options.includes('');
  const fits = options.length >= 2 && options.length <= rules.pollOptions;
  if (body.interaction || body.markdown.trim() === '' || !each || !fits) return 422;
  return undefined;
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

const chosen = (a: Answer) => a.values.choice?.selected ?? [];

/** The votes of each option value of the answers. */
function countsOf(answers: Answer[]): Record<string, number> {
  const out: Record<string, number> = {};
  for (const a of answers) for (const v of chosen(a)) out[v] = (out[v] ?? 0) + 1;
  return out;
}

export const isAnonymous = (f: Form | undefined) => f?.poll?.ballot === 'anonymous';

/** What readers see of an anonymous poll: nothing while it is open; at
 * closing how many voted and, from countsFrom voters on, the counts. */
function anonymousTally(f: Form): { voters: number; counts?: Record<string, number> } {
  if (f.closedAt === undefined) return { voters: 0 };
  const voters = f.answers.length;
  return voters >= countsFrom ? { voters, counts: countsOf(f.answers) } : { voters };
}

/** Closes a form, which shows an anonymous poll's counts. */
export function closeForm(f: Form) {
  f.closedAt ??= new Date().toISOString();
}

/** The poll of a form with its counts and the caller's choice; `may` is
 * whether the caller may answer the open form. */
function pollView(f: Form, mine: Answer | undefined, may: boolean): Poll | undefined {
  if (!f.poll) return undefined;
  const choice = f.ui.components.find((c) => c.name === 'choice');
  const anonymous = isAnonymous(f);
  const tally = anonymous
    ? anonymousTally(f)
    : { voters: f.answers.length, counts: countsOf(f.answers) };
  const counts = tally.counts ?? {};
  return {
    ...f.poll,
    voters: tally.voters,
    voted: mine !== undefined,
    countsShown: tally.counts !== undefined,
    canChange: may && mine !== undefined && f.poll.votes === 'changeable',
    options: (choice?.options ?? []).map((o) => ({ ...o, votes: counts[o.value] ?? 0 })),
    ...(mine && !anonymous ? { myChoice: chosen(mine) } : {}),
    ...(anonymous ? { linkable: f.closedAt === undefined } : {}),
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
 * when `member`. An anonymous poll names no voter and no choice. */
export function formView(messageId: string, me: string, member: boolean): Interaction | undefined {
  const f = forms.get(messageId);
  if (!f) return undefined;
  const mine = f.answers.find((a) => a.userId === me);
  const last = f.answers.at(-1);
  const may =
    member && f.closedAt === undefined && (f.people.length === 0 || f.people.includes(me));
  const poll = pollView(f, mine, may);
  const anonymous = isAnonymous(f);
  return {
    ui: f.ui,
    people: f.people,
    perPerson: f.perPerson,
    answerCount: anonymous ? anonymousTally(f).voters : f.answers.length,
    canAnswer: may && !mine,
    ...(poll ? { poll } : {}),
    ...(f.closedAt === undefined ? {} : { closedAt: f.closedAt }),
    ...(last && !anonymous
      ? { lastAnswer: { userId: last.userId, action: last.action, answeredAt: last.answeredAt } }
      : {}),
    ...(mine && !anonymous ? { myAnswer: mine } : {}),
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
