// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { fromFields } from '../../../ui/when';

type NewPoll = components['schemas']['NewPoll'];

/** The fewest options a poll takes, and the longest option (the API's). */
export const fewestOptions = 2;
export const longestOption = 80;
export const longestQuestion = 2000;

/** A time the dialog may set: off, or a day and a time of day in the
 * person's time zone. */
export interface TimeDraft {
  on: boolean;
  day: string;
  time: string;
}

/** What the poll dialog holds. An option's key stays with it while it
 * moves, so its field keeps the focus. */
export interface PollDraft {
  question: string;
  options: { key: string; text: string }[];
  multiple: boolean;
  votes: components['schemas']['PollVotes'];
  ballot: components['schemas']['PollBallot'];
  closes: TimeDraft;
  remind: TimeDraft;
  recordsDecision: boolean;
}

/** What is wrong with a draft, by field: `question`, `option-<key>`,
 * `closes`, `remind`; each the key of its text under chat.pollDialog. */
export type Problems = Partial<Record<string, string>>;

/** An instant of a time draft that is on; undefined while incomplete. */
const instant = (d: TimeDraft, zone: string) =>
  d.on ? fromFields(d.day, d.time, zone) : undefined;

const minute = 60_000;

/** The problem with the closing of an anonymous poll in an encrypted
 * channel: it closes only at a set time, 15 minutes to 30 days ahead, so
 * that no ballot's time or an early closing tells whose it is. */
function sealedClosing(closes: Date | undefined, now: Date): string | undefined {
  if (!closes) return 'notAfterNow';
  const ahead = closes.getTime() - now.getTime();
  if (ahead < 15 * minute) return 'closesSoon';
  return ahead > 30 * 24 * 60 * minute ? 'closesLate' : undefined;
}

/** The problems of a draft, at `now` in `zone`, as the server would refuse
 * them: a question, every option written and each once, times after now
 * and the reminder before the closing; `sealed` in an encrypted channel. */
export function problemsOf(d: PollDraft, zone: string, now: Date, sealed = false): Problems {
  const out: Problems = {};
  if (d.question.trim() === '') out.question = 'questionMissing';
  const seen = new Set<string>();
  for (const o of d.options) {
    const text = o.text.trim();
    if (text === '') out[`option-${o.key}`] = 'optionMissing';
    else if (seen.has(text)) out[`option-${o.key}`] = 'optionTwice';
    seen.add(text);
  }
  return { ...out, ...timeProblems(d, zone, now, sealed) };
}

function timeProblems(d: PollDraft, zone: string, now: Date, sealed: boolean): Problems {
  const out: Problems = {};
  const closes = instant(d.closes, zone);
  const remind = instant(d.remind, zone);
  if (d.closes.on && (!closes || closes <= now)) out.closes = 'notAfterNow';
  else if (sealed && d.ballot === 'anonymous') {
    const problem = sealedClosing(closes, now);
    if (problem) out.closes = problem;
  }
  if (d.remind.on && (!remind || remind <= now)) out.remind = 'notAfterNow';
  else if (remind && closes && remind >= closes) out.remind = 'notBeforeClosing';
  return out;
}

/** The poll postMessage takes, of a draft without problems. */
export function newPoll(d: PollDraft, zone: string): NewPoll {
  const closes = instant(d.closes, zone);
  const remind = instant(d.remind, zone);
  return {
    options: d.options.map((o) => o.text.trim()),
    multiple: d.multiple,
    votes: d.votes,
    ballot: d.ballot,
    recordsDecision: d.recordsDecision,
    ...(closes ? { closesAt: closes.toISOString() } : {}),
    ...(remind ? { remindAt: remind.toISOString() } : {}),
  };
}
