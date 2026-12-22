// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { composing } from './composing';

// Safari ends the composition before the Enter that confirmed the word.
test('the Enter that confirms a word belongs to the input method, in Safari too', () => {
  const enter = (init: { isComposing?: boolean; keyCode?: number }) =>
    new KeyboardEvent('keydown', { key: 'Enter', ...init });
  expect(composing(enter({ isComposing: true }))).toBe(true);
  expect(composing(enter({ keyCode: 229 }))).toBe(true);
  expect(composing(enter({ keyCode: 13 }))).toBe(false);
});
