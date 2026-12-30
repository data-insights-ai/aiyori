// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Kind, openCount } from './inboxItems';

const items = (kind: Kind, count: number) => Array.from({ length: count }, () => ({ kind }));

// The server's bound is the same (inbox_test.go).
test("the icon's number counts one page of threads, however many are loaded", () => {
  const others = [...items('direct', 1), ...items('channel', 3), ...items('reaction', 2)];
  expect(openCount([...others, ...items('thread', 50)])).toBe(51);
  expect(openCount([...others, ...items('thread', 80)])).toBe(51);
});
