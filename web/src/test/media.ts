// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act } from '@testing-library/react';

/** Makes exactly these media queries match until the test ends: a phone's
 * width, a touch screen, reduced motion. test/setup.ts answers every other
 * query as a desk does. The function returned makes others match from then
 * on and tells who listens, as a turned phone or a resized window does. */
export function matchOnly(...queries: string[]) {
  let matching = queries;
  const listeners = new Set<() => void>();
  const spy = vi.spyOn(window, 'matchMedia').mockImplementation(
    (media: string) =>
      ({
        matches: matching.includes(media),
        media,
        addEventListener: (_: string, changed: () => void) => listeners.add(changed),
        removeEventListener: (_: string, changed: () => void) => listeners.delete(changed),
      }) as unknown as MediaQueryList,
  );
  onTestFinished(() => {
    spy.mockRestore();
  });
  return (...next: string[]) => {
    matching = next;
    act(() => {
      for (const changed of [...listeners]) changed();
    });
  };
}
