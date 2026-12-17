// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test, vi } from 'vitest';

import type { FeatureManifest } from '.';

// The pages come with the router, which shows them once loaded.
const pages = new Set(['routes', 'standalone', 'settings', 'admin']);

/** A part in a chunk of its own that has not loaded yet
 * (lazyRouteComponent keeps its preload until then). */
function waiting(part: unknown): boolean {
  return (
    typeof part === 'function' && typeof (part as { preload?: unknown }).preload === 'function'
  );
}

/** The slots whose parts, or parts' fields, still wait for their chunk. */
function notLoaded(features: readonly FeatureManifest[]): string[] {
  return features.flatMap((feature) =>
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
}

// A part that loads only as it first renders waits in its own empty
// boundary (PartBoundary); preloaded, it shows with the page. Opening a
// service account once hid all of Administration → Agents.
test('every part a feature plugs into a slot is loaded with the signed-in frame', async () => {
  // Fresh manifests, whose parts no earlier test file in this worker has
  // rendered and so loaded (vite.config.ts, isolate).
  vi.resetModules();
  await import('../../app/features');
  const slots = await import('.');
  expect(notLoaded(slots.installedFeatures())).not.toEqual([]);
  await slots.preloadSlots();
  expect(notLoaded(slots.installedFeatures())).toEqual([]);
});
