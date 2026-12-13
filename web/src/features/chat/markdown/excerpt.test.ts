// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { describe, expect, it } from 'vitest';

import { excerpt } from './excerpt';

const bob = '0193a5d0-0000-7000-8000-000000000002';

describe('excerpt', () => {
  it('reads Markdown as plain text on one line', () => {
    expect(excerpt('Reminder: the **retro** starts _today_ in `room 3`.')).toBe(
      'Reminder: the retro starts today in room 3.',
    );
    expect(excerpt('# Plan\n- one\n- [two](https://example.com)\n> quoted')).toBe(
      'Plan one two quoted',
    );
    expect(excerpt('```go\nfunc main() {}\n```\nsnake_case stays')).toBe(
      'func main() {} snake_case stays',
    );
  });

  it('shows a mention as its name, never its token', () => {
    const nameOf = (id: string) => (id === bob ? 'Bob' : undefined);
    expect(excerpt(`<@channel> the office is closed, <@${bob}>.`, nameOf)).toBe(
      '@channel the office is closed, @Bob.',
    );
    expect(excerpt('Ask <@0193a5d0-0000-7000-8000-00000000ffff>')).toBe('Ask @…');
  });

  it('cuts a long text short', () => {
    expect(excerpt('a'.repeat(200), undefined, 10)).toBe(`${'a'.repeat(9)}…`);
  });
});
