// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
let time = new AbortController();

/** The time of the account that is signed in now: aborted as it signs out,
 * its session ends or another person is found signed in. Work that
 * outlives its component takes it as it starts, hands it to its requests
 * and looks at it after every wait. */
export const accountSignal = (): AbortSignal => time.signal;

/** Ends the time of the account that was signed in, before the next one's
 * begins. */
export function endAccount() {
  time.abort();
  time = new AbortController();
}

/** What `work` gives, unless the account that is signed in now is not any
 * more by then: it fails then, so nothing of it is written or shown. */
export function sameAccount<T>(work: Promise<T>): Promise<T> {
  const account = accountSignal();
  return work.finally(() => {
    account.throwIfAborted();
  });
}
