// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { safeHref } from './accepted';

test.each([
  ['https://example.org/a%20b?q=1#x', true],
  ['http://ada:p%40ss@example.org', true],
  ['mailto:24support@example.org', true],
  ['https://', false],
  ['example.org', false],
  ['javascript:alert(1)', false],
  ['https://ex%41mple.org', false],
  ['https://example.org/%zz', false],
  ['mailto://ada@example.org', false],
  ['mailto:#b', false],
  ['https://example.org\\docs', false],
  ['http://ü@example.org', false],
  ['http://a"b@example.org', false],
  ['https://a`b.org', false],
  ['https://a{b}.org', false],
  ['https://münchen.example', true],
  ['https://[::1]:8080/a', true],
  // The server counts bytes.
  [`https://example.org/${'ü'.repeat(1015)}`, false],
  [`https://example.org/${'u'.repeat(1015)}`, true],
])('the server takes %s as a link: %s', (href, taken) => {
  expect(safeHref(href)).toBe(taken);
});
