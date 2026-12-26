// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';

import { liveBlockAt } from './address';

test('an address says its kind and parameters as the kind takes them', () => {
  const channelId = '0197a1b2-0000-7000-8000-000000000001';
  expect(liveBlockAt(`aiyori:live/entries?channelId=${channelId}&open=true`)).toEqual({
    kind: 'entries',
    params: { channelId, open: true },
  });
  expect(liveBlockAt('aiyori:live/query?limit=5&q=2026')).toEqual({
    kind: 'query',
    params: { limit: 5, q: '2026' },
  });
  expect(liveBlockAt('aiyori:live/charts')).toEqual({ kind: 'charts', params: {} });
});

test('NUL is read as the server reads it, in the kind and in a parameter', () => {
  expect(liveBlockAt('aiyori:live/%00')).toEqual({ kind: '\0', params: {} });
  expect(liveBlockAt('aiyori:live/query?q=a%00b')).toEqual({
    kind: 'query',
    params: { q: 'a\0b' },
  });
});

test.each([
  'https://example.com/',
  'aiyori:live/%',
  'aiyori:live/%ff',
  'aiyori:live/query?q=%zz',
  'aiyori:live/query?q=a;limit=5',
])('%s is no live block', (address) => {
  expect(liveBlockAt(address)).toBeUndefined();
});

test.each([
  'aiyori:live/',
  'aiyori:live/?',
  'aiyori:live/a?&&=',
  'aiyori:live/a?q=%ff',
  'aiyori:live/a?007=007',
])('%s is read without a failure', (address) => {
  expect(liveBlockAt(address)).toBeDefined();
});
