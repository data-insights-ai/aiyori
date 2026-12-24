// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import type { Screen } from './screen';
import { german as de } from './texts';

// A workflow an assistant proposed to Ada: in Waiting for you, and in its
// builder, with the marks on what she did not write.

type Workflow = ReturnType<
  (typeof import('../../src/features/workflows/mocks/drafts'))['asDraftMock']
>;

interface Mocks {
  asks: Pick<typeof import('../../src/features/workflows/mocks/asks'), 'reviewChangedMock'>;
  drafts: Pick<typeof import('../../src/features/workflows/mocks/drafts'), 'asDraftMock'>;
  workflows: Pick<
    typeof import('../../src/features/workflows/mocks/workflowState'),
    'changed' | 'current'
  >;
  identity: Pick<typeof import('../../src/features/identity/mocks/identity'), 'mockAccounts'>;
}

const name = 'Report build failures';

/** Proposes the workflow in the mocks, in the channel of the seeded
 * standup, and returns its id. */
const propose = (page: Page) =>
  page.evaluate(async (name) => {
    const load = async <T>(path: string) => (await import(path)) as T;
    const { asDraftMock } = await load<Mocks['drafts']>('/src/features/workflows/mocks/drafts.ts');
    const { reviewChangedMock } = await load<Mocks['asks']>(
      '/src/features/workflows/mocks/asks.ts',
    );
    const { changed, current } = await load<Mocks['workflows']>(
      '/src/features/workflows/mocks/workflowState.ts',
    );
    const { mockAccounts } = await load<Mocks['identity']>(
      '/src/features/identity/mocks/identity.ts',
    );
    const { workflows } = current();
    const standup = workflows.find((w) => w.name === 'Daily standup');
    if (!standup) throw new Error('the seed has no standup');
    const by = mockAccounts()[1]?.id ?? '';
    const hook = 'https://hooks.elsewhere.example/services/builds/incoming?team=platform';
    const text = `The nightly build failed. <@${by}>, please look at the log.`;
    const at = '2026-11-27T09:40:00Z';
    const base: Workflow = {
      ...standup,
      id: crypto.randomUUID(),
      name,
      definition: {
        trigger: { kind: 'message', words: ['build failed'] },
        steps: [
          { id: 'say', kind: 'post', text },
          { id: 'call', kind: 'call', url: hook },
          { id: 'start', kind: 'start', workflowId: standup.id },
          {
            id: 'again',
            kind: 'repeat',
            everyMinutes: 60,
            rounds: 3,
            do: [
              {
                id: 'tell',
                kind: 'connector',
                connectorId: crypto.randomUUID(),
                tool: 'send_message',
                input: { channel: 'C0123ABC', text: '{{trigger.text}}' },
              },
              { id: 'log', kind: 'document', write: 'section', heading: 'Builds', text: 'Failed.' },
            ],
          },
        ],
      },
      createdAt: at,
      updatedAt: at,
    };
    const draft = asDraftMock(base, by, [
      { value: hook, paths: ['/definition/steps/1/url'], from: [{ kind: 'toolResult' }] },
      { value: 'C0123ABC', paths: ['/definition/steps/3/do/0/input/channel'], from: [] },
      { value: `<@${by}>`, paths: ['/definition/steps/0/text'], from: [{ kind: 'file' }] },
    ]);
    workflows.push(draft);
    changed(draft);
    reviewChangedMock(draft);
    return draft.id;
  }, name);

const proposal = (page: Page) => page.getByRole('region', { name: de('Proposed workflow') });
const waiting = (page: Page) =>
  page.getByRole('region', { name: de('{{name}} waits for you to check it', { name }) });

async function openDraft(page: Page) {
  const id = await propose(page);
  await page.evaluate((to) => {
    history.pushState(null, '', to);
    dispatchEvent(new PopStateEvent('popstate'));
  }, `/workflows/${id}`);
  await expect(proposal(page).getByText(de('Not written by you')).first()).toBeVisible();
}

export const draftScreens: Screen[] = [
  {
    name: 'workflow-draft-waiting',
    path: () => '/activity',
    open: async (page) => {
      await propose(page);
      await expect(waiting(page)).toBeVisible();
    },
    shown: (page) => waiting(page).scrollIntoViewIfNeeded(),
  },
  { name: 'workflow-draft-builder', path: () => '/activity', open: openDraft },
  {
    // Its steps with their marks and "Enable", which a phone shows further down.
    name: 'workflow-draft-steps',
    path: () => '/activity',
    open: openDraft,
    shown: (page) =>
      proposal(page)
        .getByRole('button', { name: de('Enable workflow') })
        .scrollIntoViewIfNeeded(),
  },
];
