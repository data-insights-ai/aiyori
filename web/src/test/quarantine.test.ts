// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The quarantine list of the end-to-end tests (e2e/quarantine.json) names
// tests that exist, with a day and a reason, and holds none for longer
// than maxDays: a held-out test is fixed or deleted, not forgotten.
import quarantine from '../../e2e/quarantine.json';

const maxDays = 30;
const day = /^\d{4}-\d{2}-\d{2}$/;
const specs = import.meta.glob('../../e2e/*.spec.ts', {
  query: '?raw',
  import: 'default',
  eager: true,
});

/** What is wrong with an entry's test: none when it names a spec of e2e/
 * and a title in it. */
function testProblem(test: unknown, specSources: Record<string, string>): string[] {
  const parts = typeof test === 'string' ? test.split(' › ') : [];
  const title = parts[parts.length - 1] ?? '';
  const source = specSources[`../../e2e/${parts[0] ?? ''}`];
  if (parts.length < 2 || source === undefined)
    return ['test: "<file>.spec.ts › … › <title>" of a spec in e2e/'];
  return source.includes(title) ? [] : [`test: no test titled "${title}"`];
}

/** What is wrong with an entry's day: none for a past day within maxDays. */
function sinceProblem(since: unknown, today: Date): string[] {
  const at =
    typeof since === 'string' && day.test(since) ? new Date(`${since}T00:00:00Z`) : undefined;
  if (at === undefined || Number.isNaN(at.getTime()) || at > today)
    return ['since: a past day, YYYY-MM-DD'];
  return today.getTime() - at.getTime() > maxDays * 86_400_000
    ? [`since: held out more than ${String(maxDays)} days`]
    : [];
}

/** The problems of one entry, empty when it is well-formed. */
function problems(
  entry: { test?: unknown; since?: unknown; reason?: unknown },
  today: Date,
  specSources: Record<string, string>,
): string[] {
  const reason =
    typeof entry.reason === 'string' && entry.reason.trim() !== ''
      ? []
      : ['reason: why it is held out'];
  return [...testProblem(entry.test, specSources), ...sinceProblem(entry.since, today), ...reason];
}

test('the quarantine list is well-formed and holds no test for more than 30 days', () => {
  const tests: unknown[] = quarantine.tests;
  const named = tests.map((entry) => (entry as { test?: unknown }).test);
  expect(new Set(named).size).toBe(named.length);
  const found = tests.flatMap((entry) =>
    problems(entry as Record<string, unknown>, new Date(), specs).map(
      (p) => `${JSON.stringify(entry)}: ${p}`,
    ),
  );
  expect(found).toEqual([]);
});

test('an entry needs a spec and title that exist, a past day within 30 days and a reason', () => {
  const today = new Date('2026-12-08T12:00:00Z');
  const sources = { '../../e2e/chat.spec.ts': "test('a person writes', …)" };
  expect(
    problems(
      { test: 'chat.spec.ts › a person writes', since: '2026-12-01', reason: 'flaky' },
      today,
      sources,
    ),
  ).toEqual([]);
  expect(
    problems({ test: 'chat.spec.ts › nobody', since: '2026-12-01', reason: 'x' }, today, sources),
  ).toHaveLength(1);
  expect(
    problems(
      { test: 'gone.spec.ts › a person writes', since: '2026-12-01', reason: 'x' },
      today,
      sources,
    ),
  ).toHaveLength(1);
  expect(
    problems(
      { test: 'chat.spec.ts › a person writes', since: '2026-10-01', reason: 'x' },
      today,
      sources,
    ),
  ).toHaveLength(1);
  expect(
    problems(
      { test: 'chat.spec.ts › a person writes', since: '2026-12-09', reason: 'x' },
      today,
      sources,
    ),
  ).toHaveLength(1);
  expect(
    problems(
      { test: 'chat.spec.ts › a person writes', since: '1.12.2026', reason: '' },
      today,
      sources,
    ),
  ).toHaveLength(2);
});
