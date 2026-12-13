// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';

import { mailQuoteMarkdown, plainLine } from './mailQuote';

test('a shared mail is a quoted card, written as it is', () => {
  const mail = {
    id: 'm1',
    threadId: 't1',
    from: { name: 'Grace', email: 'grace@customer.example' },
    to: [],
    subject: 'Offer *now*',
    link: 'https://mail.google.com/mail/#all/m1',
  };
  expect(mailQuoteMarkdown(mail, 'Hi,\n\n40 seats?\n', '1 Dec 2026', '(no subject)')).toBe(
    '> **Offer \\*now\\***\n> Grace <grace@customer.example> · 1 Dec 2026\n>\n> Hi,\n>\n> 40 seats?',
  );
  expect(mailQuoteMarkdown(mail, '  ', 'today', '(no subject)')).not.toContain('>\n>');
  expect(mailQuoteMarkdown({ ...mail, subject: '' }, '', 'today', '(kein Betreff)')).toContain(
    '**(kein Betreff)**',
  );
});

test('a mail mentions nobody and formats no block, whatever its sender wrote', () => {
  for (const [line, plain] of [
    ['<@channel> and <@here> read this', '\\<@channel> and \\<@here> read this'],
    [
      'ping <@0193a5d0-0000-7000-8000-000000000003> <@group:sales>',
      'ping \\<@0193a5d0-0000-7000-8000-000000000003> \\<@group:sales>',
    ],
    ['# Heading', '\\# Heading'],
    ['- item', '\\- item'],
    ['* item', '\\* item'],
    ['1. first', '1\\. first'],
    ['2) second', '2\\) second'],
    ['| a | b |', '\\| a | b |'],
    ['---', '\\---'],
    ['===', '\\==='],
    ['> quoted', '\\> quoted'],
    ['    indented code', 'indented code'],
    ['[x]: https://evil.example', '\\[x]: https://evil.example'],
    ['Grace <grace@customer.example>', 'Grace <grace@customer.example>'],
    ['-5 degrees', '-5 degrees'],
  ]) {
    expect(plainLine(line as string)).toBe(plain);
  }
});
