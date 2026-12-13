// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** Makes exactly these media queries match until the test ends: a phone's
 * width, a touch screen, reduced motion. test/setup.ts answers every other
 * query as a desk does. */
export function matchOnly(...queries: string[]) {
  const spy = vi.spyOn(window, 'matchMedia').mockImplementation(
    (media: string) =>
      ({
        matches: queries.includes(media),
        media,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList,
  );
  onTestFinished(() => {
    spy.mockRestore();
  });
}
