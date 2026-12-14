// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { bearerAfter } from './bearer';

const url = 'https://tool.example.org/hook';

test('the mock keeps and refuses a token as the server does', () => {
  expect(bearerAfter(false, url, url, 'Bearer key')).toBe(true);
  expect(bearerAfter(false, url, url, 'bearer\tkey')).toBe(true);
  expect(bearerAfter(false, url, url, `Bearer ${'a'.repeat(4096)} `)).toBe(true);
  expect(bearerAfter(true, url, url, '')).toBe(false);
  for (const refused of ['Bearer\nkey', '   ', 'Bearer ', 'two words', 'a'.repeat(4097)])
    expect(bearerAfter(false, url, url, refused)).toHaveProperty('refused');
});
