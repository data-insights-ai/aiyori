// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';

import fixture from '../../../../../../internal/chat/mentions/testdata/mention-tokens.json?raw';
import { createQueryClient } from '../../../../app/queryClient';
import { Markdown } from '../Markdown';

interface Case {
  name: string;
  markdown: string;
  people: string[];
  groups?: string[];
  broadcast?: string;
}

// The server reads the same cases (internal/chat/mentions/tokens_test.go), so
// a chip shows exactly where a token notifies.
const { cases } = JSON.parse(fixture) as { cases: Case[] };

test.each(cases)(
  '$name: chips where the server notifies',
  ({ markdown, people, groups, broadcast }) => {
    const { container } = render(
      <QueryClientProvider client={createQueryClient()}>
        <Markdown id="m1" text={markdown} />
      </QueryClientProvider>,
    );
    const chips = [...container.querySelectorAll('[data-mention]')].map(
      (chip) => chip.getAttribute('data-mention') ?? '',
    );
    const shown = chips.includes('channel')
      ? 'channel'
      : chips.includes('here')
        ? 'here'
        : undefined;
    const named = [...new Set(chips.filter((id) => id !== 'channel' && id !== 'here'))];
    expect(named.filter((id) => !id.startsWith('group:'))).toEqual(people);
    expect(named.filter((id) => id.startsWith('group:'))).toEqual(
      (groups ?? []).map((id) => `group:${id}`),
    );
    expect(shown).toBe(broadcast);
  },
);
