// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { completed } from './LinkForm';

test.each([
  ['https://', ''],
  ['example.org/docs', 'https://example.org/docs'],
  ['localhost:3000', 'https://localhost:3000'],
  ['ada@example.org', 'mailto:ada@example.org'],
  ['mailto:24support@example.org', 'mailto:24support@example.org'],
  ['tel:110', 'tel:110'],
  ['http://example.org', 'http://example.org'],
  ['/channels/1', '/channels/1'],
])('%s is meant as %s', (typed, meant) => {
  expect(completed(typed)).toBe(meant);
});
