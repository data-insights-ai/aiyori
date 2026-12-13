// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

type Waiter<T> = { resolve: (found: T | null) => void; reject: (reason: unknown) => void };

/**
 * Reads things by id in batches: every id asked for in the same task goes
 * out in one request (of up to `max`) once the task ends, so a screen that
 * names many things sends one request, not one per thing. `send` reads a
 * batch and returns what it found by id; an id it leaves out is null.
 */
export function batched<T>(
  send: (ids: string[]) => Promise<Map<string, T>>,
  max = 100,
): (id: string) => Promise<T | null> {
  // The ids asked for in this task, sent together once it ends.
  const waiting = new Map<string, Waiter<T>[]>();
  const sendBatch = async (batch: [string, Waiter<T>[]][]) => {
    try {
      const found = await send(batch.map(([id]) => id));
      for (const [id, waiters] of batch) for (const w of waiters) w.resolve(found.get(id) ?? null);
    } catch (reason) {
      for (const [, waiters] of batch) for (const w of waiters) w.reject(reason);
    }
  };
  const flush = () => {
    const all = [...waiting];
    waiting.clear();
    for (let i = 0; i < all.length; i += max) void sendBatch(all.slice(i, i + max));
  };
  return (id) =>
    new Promise((resolve, reject) => {
      if (waiting.size === 0) queueMicrotask(flush);
      waiting.set(id, [...(waiting.get(id) ?? []), { resolve, reject }]);
    });
}
