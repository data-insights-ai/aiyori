// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { lineDiff } from './lineDiff';

test('a comparison keeps the common lines and marks what was removed and added', () => {
  expect(lineDiff('a\nb\nc', 'a\nx\nc\nd')).toEqual([
    { kind: 'same', text: 'a' },
    { kind: 'removed', text: 'b' },
    { kind: 'added', text: 'x' },
    { kind: 'same', text: 'c' },
    { kind: 'added', text: 'd' },
  ]);
  expect(lineDiff('', 'new')).toEqual([{ kind: 'added', text: 'new' }]);
  expect(lineDiff('old', '')).toEqual([{ kind: 'removed', text: 'old' }]);
});
