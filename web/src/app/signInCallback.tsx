// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading, Page, PageHeader, PageHeaderTitle, Stack } from '@data-insights-ai/ui';
import { type ReactNode, useEffect, useState } from 'react';

import { usePageTitle } from './pageTitle';

/** What a provider sent back in the address after a sign-in: its state
 * and each of the keys present. */
export function signInAnswer<K extends string>(keys: readonly K[]) {
  const q = new URLSearchParams(window.location.search);
  const present: Partial<Record<K, string>> = {};
  for (const key of keys) {
    const v = q.get(key);
    if (v) present[key] = v;
  }
  return { state: q.get('state') ?? '', ...present };
}

/** The finishes this document sent, by their state: a callback page that
 * mounts again (its route rendered anew, StrictMode) waits for the first
 * instead of sending the state, which is used once, a second time. */
const finishes = new Map<string, Promise<unknown>>();

/** Where the history entry keeps the state of the answer it held, so a
 * remount knows which finish to wait for. */
const entryKey = 'signInState';

function entryState(): string {
  const entry: unknown = window.history.state;
  if (entry && typeof entry === 'object' && entryKey in entry) {
    const state = (entry as Record<string, unknown>)[entryKey];
    if (typeof state === 'string') return state;
  }
  return '';
}

/** How a sign-in's finish went: nothing to finish (the page loaded again
 * or without an answer), waiting, done, or refused. */
export type Finished<R> =
  | { status: 'nothing' }
  | { status: 'pending' }
  | { status: 'done'; data: R }
  | { status: 'failed'; error: Error };

/** Finishes a sign-in once, from this session, with the answer read when
 * the page opened. The code is used then, so it does not stay in the
 * address or the history. A page without an answer, reloaded after the
 * code was used, or opened from a bookmark, finishes nothing. */
export function useFinishOnce<A extends { state: string }, R>(
  read: () => A,
  finish: (answer: A) => Promise<R>,
): Finished<R> {
  const [answer] = useState(read);
  const state = answer.state || entryState();
  const [finished, setFinished] = useState<Finished<R>>(() =>
    state && (answer.state || finishes.has(state)) ? { status: 'pending' } : { status: 'nothing' },
  );
  const waits = finished.status === 'pending';
  useEffect(() => {
    if (!waits) return;
    let run = finishes.get(state) as Promise<R> | undefined;
    if (!run) {
      run = finish(answer);
      finishes.set(state, run);
      window.history.replaceState(
        { ...(window.history.state as object | null), [entryKey]: state },
        '',
        window.location.pathname,
      );
    }
    let live = true;
    run.then(
      (data) => {
        if (live) setFinished({ status: 'done', data });
      },
      (error: unknown) => {
        if (live)
          setFinished({
            status: 'failed',
            error: error instanceof Error ? error : new Error(String(error)),
          });
      },
    );
    return () => {
      live = false;
    };
  }, [waits, state, answer, finish]);
  return finished;
}

/** The page a provider sends the browser back to: its title, a wait
 * while the sign-in finishes, then how it went. */
export function SignInCallbackPage({
  title,
  finishing,
  pending,
  children,
}: {
  title: string;
  finishing: string;
  pending: boolean;
  children: ReactNode;
}) {
  usePageTitle(title);
  return (
    <Page>
      <PageHeader>
        <PageHeaderTitle>{title}</PageHeaderTitle>
      </PageHeader>
      <Stack gap={16}>
        {pending && <Loading label={finishing} />}
        {children}
      </Stack>
    </Page>
  );
}
