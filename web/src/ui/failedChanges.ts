// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A change that fails is said to the person: by the page that made it, or,
// when nothing on the page says it (a menu item, a reaction, a dialog left
// meanwhile), by a toast.
import type { QueryClient } from '@tanstack/react-query';

/** The errors something on the page says. */
const said = new WeakSet<Error>();

/** Notes that the page says `error` itself. ErrorText and failureText do
 * it; a part that says an error in words of its own calls it. */
export function saysError(error: unknown): void {
  if (error instanceof Error) said.add(error);
}

/** The meta of a change the app makes by itself (a read position, a
 * draft): the person asked for nothing, so its failure is not said. */
export const quietChange = { quiet: true };

/** Calls `say` with the error of every change that failed and that nothing
 * on the page says, once the page had its turn: the change's observers
 * hear of the failure in a timeout of their own (TanStack's
 * notifyManager) and render at once, so the second timeout from here is
 * after them. A change that was ended (AbortError), or forgotten with its
 * account while it ran, is not said: whoever reads it now did not ask. */
export function onUnsaidFailure(client: QueryClient, say: (error: Error) => void): void {
  client.getMutationCache().subscribe((event) => {
    if (event.type !== 'updated' || event.action.type !== 'error') return;
    const error: unknown = event.action.error;
    const { mutation } = event;
    if (!(error instanceof Error) || mutation.meta?.['quiet'] === true) return;
    if (error.name === 'AbortError') return;
    setTimeout(() => {
      setTimeout(() => {
        const forgotten = !client
          .getMutationCache()
          .getAll()
          .some((m) => m === mutation);
        if (!said.has(error) && !forgotten) say(error);
      });
    });
  });
}
