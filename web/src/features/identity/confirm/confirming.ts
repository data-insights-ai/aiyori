// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Declined, isSignInAgain } from '../../../api/problem';

// The one question a change refused for a stale session asks, from
// outside React (the mutations): the shells show it, wherever the change
// started (ConfirmItsYouDialog).
let answer: ((yes: boolean) => void) | undefined;
let question: Promise<boolean> | undefined;
const listeners = new Set<() => void>();

function notify() {
  for (const listener of listeners) listener();
}

export const asking = {
  subscribe: (listener: () => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  },
  get: () => answer !== undefined,
};

/** Asks the person to confirm who they are; resolves true once they did
 * (the session is fresh), false on cancel. A single sign-on leaves the
 * page instead, so it never resolves. Changes that ask while the question
 * is open wait for the same answer. */
export function confirmItsYou(): Promise<boolean> {
  question ??= new Promise((resolve) => {
    answer = (yes) => {
      answer = undefined;
      question = undefined;
      notify();
      resolve(yes);
    };
    notify();
  });
  return question;
}

/** Ends the question with the person's answer. */
export function answerConfirm(yes: boolean) {
  answer?.(yes);
}

/** Sends a change; when the server refuses it for a stale session
 * (sign-in-again), asks the person to confirm who they are and sends it
 * once more. Cancel throws Declined, which leaves the page as it was. */
export async function freshly<R extends { error?: { type?: string } }>(
  send: () => Promise<R>,
): Promise<R> {
  const first = await send();
  if (!first.error || !isSignInAgain(first.error)) return first;
  if (!(await confirmItsYou())) throw new Declined();
  return send();
}
