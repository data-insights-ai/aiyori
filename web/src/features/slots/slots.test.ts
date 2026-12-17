// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';

import { installedFeatures, preloadSlots } from '.';

// The pages come with the router, which shows them once loaded.
const pages = new Set(['routes', 'standalone', 'settings', 'admin']);

/** A part in a chunk of its own that has not loaded yet
 * (lazyRouteComponent keeps its preload until then). */
function waiting(part: unknown): boolean {
  return (
    typeof part === 'function' && typeof (part as { preload?: unknown }).preload === 'function'
  );
}

// A part that loads only as it first renders has no Suspense of its own:
// it hides the whole page until its chunk is there (the router's boundary
// holds it). Opening a service account blanked Administration → Agents.
test('every part a feature plugs into a slot is loaded with the signed-in frame', async () => {
  await preloadSlots();
  const notLoaded = installedFeatures().flatMap((feature) =>
    Object.entries(feature as Record<string, unknown>)
      .filter(([key, entries]) => !pages.has(key) && Array.isArray(entries))
      .flatMap(([key, entries]) =>
        (entries as unknown[])
          .flatMap((entry): unknown[] => [
            entry,
            ...(entry !== null && typeof entry === 'object'
              ? Object.values(entry as Record<string, unknown>)
              : []),
          ])
          .filter(waiting)
          .map(() => key),
      ),
  );
  expect(notLoaded).toEqual([]);
});
