// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { messageLines, withEmptyLines } from './lines';

test('a message keeps at most two empty lines after a break, none at its ends', () => {
  expect(messageLines('\n\na\nb\n\n\n\n\n\nc\n\n')).toBe('a\nb\n\n\n\nc');
  expect(messageLines('- x\n\n\n\n\n\ny')).toBe('- x\n\n\n\ny');
  expect(messageLines('```\n\n\n\n\nx\n```')).toBe('```\n\n\n\n\nx\n```');
});

test('the first blank line is a break, each further one an empty paragraph', () => {
  expect(withEmptyLines('a\nb')).toBe('a\nb');
  expect(withEmptyLines('a\n\nb')).toBe('a\n\nb');
  expect(withEmptyLines('a\n\n\nb')).toBe('a\n\n&nbsp;\n\nb');
  expect(withEmptyLines('a\n\n\n\nb')).toBe('a\n\n&nbsp;\n\n&nbsp;\n\nb');
  expect(withEmptyLines('- x\n\ny')).toBe('- x\n\ny');
  expect(withEmptyLines('- x\n\n\ny')).toBe('- x\n\n&nbsp;\n\ny');
  expect(withEmptyLines('```\na\n\n\nb\n```')).toBe('```\na\n\n\nb\n```');
});

test('blank lines in a fence inside a list item or a quote are code', () => {
  const listed = '- ```\n  a\n\n\n\n  [x](https://example.org)\n  ```';
  expect(withEmptyLines(listed)).toBe(listed);
  expect(messageLines(listed)).toBe(listed);
  const quoted = '> - ```\n>   a\n\n\n>   b\n>   ```';
  expect(withEmptyLines(quoted)).toBe(quoted);
});
