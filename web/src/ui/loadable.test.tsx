// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { describe, expect, it } from 'vitest';

import { loadable } from './loadable';

describe('loadable', () => {
  it('fetches again after a failed fetch, so an early preload offline does not keep the part away', async () => {
    let calls = 0;
    const part = loadable<object>(() => {
      calls += 1;
      return calls === 1 ? Promise.reject(new Error('offline')) : Promise.resolve(() => null);
    });

    await expect(part.load()).rejects.toThrow('offline');
    await part.load();
    await part.load();

    expect(calls).toBe(2);
  });
});
