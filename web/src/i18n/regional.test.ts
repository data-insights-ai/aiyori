// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { regional } from './regional';

test.each([
  ['en', ['en-GB', 'en'], 'en-GB'],
  ['de', ['en-GB', 'de-AT', 'de-DE'], 'de-AT'],
  ['es', ['en-GB', 'de-AT'], 'es'],
  ['en', ['en'], 'en'],
  // Another language that only starts alike, and a tag Intl refuses.
  ['es', ['est-EE'], 'es'],
  ['en', ['en-US@posix', 'en-IE'], 'en-IE'],
])('%s with the browser on %j formats as %s', (language, preferred, locale) => {
  expect(regional(language, preferred)).toBe(locale);
});

test('a day and a time read as the region writes them', () => {
  const at = new Date('2026-11-01T17:35:00Z');
  const read = (locale: string) =>
    new Intl.DateTimeFormat(locale, {
      day: 'numeric',
      month: 'short',
      hour: '2-digit',
      minute: '2-digit',
      timeZone: 'UTC',
    }).format(at);
  expect(read(regional('en', ['en-GB']))).toBe('1 Nov, 17:35');
});
