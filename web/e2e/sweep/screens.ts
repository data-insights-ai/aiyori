// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import { german as de, germanPattern } from './texts';

/** The ids a screen's path needs, read from the mocks once a page is up. */
export interface Ids {
  general: string;
  engineering: string;
  company: string;
  /** #agents-at-work, with an outside agent's and an assistant's answers. */
  agents: string;
  releaseRoot: string;
  bob: string;
}

/** One screen of the sweep: a route, and what opens a dialog on it. */
export interface Screen {
  name: string;
  path: (ids: Ids) => string;
  signedOut?: boolean;
  /** Waits until the page shows what it is about; by default its h1. */
  ready?: (page: Page) => Promise<void>;
  open?: (page: Page) => Promise<void>;
}

const nav = (page: Page) => page.getByRole('navigation', { name: de('Workspace') });
const header = (page: Page) => page.locator('main');
const feed = (page: Page) => page.getByRole('feed', { name: de('Messages') });
const message = (page: Page, text: string) =>
  feed(page).getByRole('article').filter({ hasText: text });

async function moreActions(page: Page, text: string, item: string) {
  const m = message(page, text);
  await m.hover();
  await m.getByRole('button', { name: de('More actions') }).click();
  await page.getByRole('menuitem', { name: item }).click();
}

const settings = [
  'profile',
  'preferences',
  'notifications',
  'devices',
  'api-keys',
  'agents',
  'ai/skills',
  'ai/skill-proposals',
  'ai/rules',
  'ai/keys',
  'connectors',
  'groups',
  'privacy',
  'encryption',
];
const admin = [
  'people',
  'workspace',
  'sign-on',
  'agents',
  'retention',
  'labels',
  'workflows',
  'imports',
  'ai/instructions',
  'ai/skills',
  'ai/rules',
  'ai/connectors',
  'ai/keys',
  'commands',
  'meeting-tools',
  'hosts',
  'switches',
  'gifs',
  'dictation',
  'scanning',
  'audit',
];

const channel = (ids: Ids) => `/channels/${ids.engineering}`;
const details = (ids: Ids) => `/channels/${ids.engineering}/details`;
const detailsTab = (tab: string) => (ids: Ids) => `${details(ids)}/${tab}`;
const generalRecord = (ids: Ids) => `/channels/${ids.general}/details/record`;
// The record's seed is in #general (src/features/memory/mocks/memory.ts),
// and so are the workflows' (src/features/workflows/mocks/seed.ts).
const generalWorkflows = (ids: Ids) => `/channels/${ids.general}/details/workflows`;
const direct = (ids: Ids) => `/direct/${ids.bob}`;
/** A direct conversation's details, opened from its header as a person
 * does; they open on the members, whose link is the current one. */
const directDetails = async (page: Page) => {
  await header(page)
    .getByRole('link', { name: de('Details'), exact: true })
    .click();
  await expect(page.getByRole('link', { name: de('Members'), exact: true })).toHaveAttribute(
    'aria-current',
    'page',
  );
};
const feedReady = async (page: Page) => {
  await expect(feed(page).getByRole('article').first()).toBeVisible();
};
/** The composer's notice of the host an outside agent sends to: the
 * workspace lets people ask agents that are no member, and a draft in
 * #engineering mentions the seeded one. */
const agentNotice = async (page: Page) => {
  await page.evaluate(async () => {
    await fetch('/api/v1/agent-settings', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mentionWithoutMembership: true }),
    });
  });
  const composer = page.getByRole('textbox', {
    name: de('Message {{place}}', { place: '#engineering' }),
  });
  await composer.pressSequentially('@Rese');
  await page
    .getByRole('listbox', { name: de('People to mention') })
    .getByRole('option', { name: /Research agent/ })
    .click();
  await expect(page.getByRole('status').filter({ hasText: /Research agent/ })).toBeVisible();
};

/** Every route, every tab and every dialog, in German. */
export const screens: Screen[] = [
  { name: 'sign-in', path: () => '/sign-in', signedOut: true },
  { name: 'join', path: () => '/join#mock-invite', signedOut: true },
  { name: 'inbox', path: () => '/' },
  { name: 'channels', path: () => '/channels' },
  { name: 'channel', path: channel, ready: feedReady },
  { name: 'channel-large', path: (ids) => `/channels/${ids.company}`, ready: feedReady },
  {
    name: 'thread',
    path: (ids) => `${channel(ids)}?thread=${ids.releaseRoot}`,
    ready: async (page) => {
      await expect(page.getByRole('region', { name: de('Thread') })).toBeVisible();
    },
  },
  {
    // An assistant's record, with what only hosted agents have.
    name: 'dialog-assistant',
    path: () => '/settings/agents',
    open: async (page) => {
      await page.getByRole('button', { name: 'Research Aid' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
    },
  },
  {
    name: 'dialog-skill-proposal',
    path: () => '/settings/ai/skill-proposals',
    open: async (page) => {
      await page.getByRole('button', { name: 'release-notes' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
    },
  },
  { name: 'details-about', path: details },
  { name: 'details-members', path: detailsTab('members') },
  { name: 'details-files', path: detailsTab('files') },
  { name: 'details-record', path: generalRecord },
  { name: 'details-workflows', path: generalWorkflows },
  {
    // A workflow with its runs, then a run with its steps.
    name: 'dialog-workflow',
    path: generalWorkflows,
    open: async (page) => {
      await page.getByRole('button', { name: 'Daily standup' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
    },
  },
  {
    name: 'dialog-workflow-run',
    path: generalWorkflows,
    open: async (page) => {
      await page.getByRole('button', { name: 'Daily standup' }).click();
      const runs = page.getByRole('region', { name: de('Latest runs') });
      await runs.getByRole('button').first().click();
      await expect(page.getByRole('list', { name: de('Steps') })).toBeVisible();
    },
  },
  {
    // The list editor on the standup: its trigger and steps as cards.
    name: 'dialog-workflow-editor',
    path: generalWorkflows,
    open: async (page) => {
      await page.getByRole('button', { name: 'Daily standup' }).click();
      await page
        .getByRole('dialog')
        .getByRole('button', { name: de('Edit'), exact: true })
        .click();
      await expect(page.getByRole('button', { name: de('Add step') }).first()).toBeVisible();
    },
  },
  {
    // A condition's branch with a step in it: the indented cards, their
    // headings and Move buttons at the narrowest widths.
    name: 'dialog-workflow-editor-nested',
    path: generalWorkflows,
    open: async (page) => {
      await page.getByRole('button', { name: 'Daily standup' }).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByRole('button', { name: de('Edit'), exact: true }).click();
      await dialog
        .getByRole('combobox', { name: de('Kind of the next step') })
        .last()
        .selectOption({ label: de('Condition') });
      await dialog
        .getByRole('button', { name: de('Add step') })
        .last()
        .click();
      const branch = dialog.locator('.workflow-editor-branch').first();
      await branch.getByRole('button', { name: de('Add step') }).click();
      await branch.getByRole('button', { name: de('Move up') }).scrollIntoViewIfNeeded();
    },
  },
  {
    name: 'dialog-workflow-new',
    path: generalWorkflows,
    open: async (page) => {
      await page
        .getByRole('button', { name: de('New workflow') })
        .first()
        .click();
      await expect(page.getByRole('button', { name: de('Add step') }).first()).toBeVisible();
    },
  },
  { name: 'details-integrations', path: detailsTab('integrations') },
  { name: 'details-agents', path: detailsTab('agents') },
  { name: 'details-retention', path: detailsTab('retention') },
  { name: 'details-direct', path: direct, ready: feedReady, open: directDetails },
  { name: 'agent-badges', path: (ids) => `/channels/${ids.agents}`, ready: feedReady },
  { name: 'composer-agent-notice', path: channel, ready: feedReady, open: agentNotice },
  { name: 'drafts', path: () => '/drafts' },
  { name: 'scheduled', path: () => '/scheduled' },
  { name: 'reminders', path: () => '/reminders' },
  { name: 'message-link', path: (ids) => `/messages/${ids.releaseRoot}` },
  { name: 'profile', path: (ids) => `/people/${ids.bob}` },
  { name: 'threads', path: () => '/threads' },
  { name: 'saved', path: () => '/saved' },
  { name: 'search', path: () => '/search?q=release' },
  { name: 'connect', path: () => '/connect/0193a5d0-0000-7000-a300-000000000001' },
  // The mock refuses any client but desk.
  { name: 'connect-refused', path: () => '/connect?response_type=code&client_id=unknown' },
  ...settings.map((t) => ({
    name: `settings-${t.replace('/', '-')}`,
    path: () => `/settings/${t}`,
  })),
  ...admin.map((t) => ({ name: `admin-${t.replace('/', '-')}`, path: () => `/admin/${t}` })),
  {
    name: 'dialog-members',
    path: channel,
    ready: feedReady,
    open: async (page) => {
      await header(page)
        .getByRole('button', { name: germanPattern('{{count}} members') })
        .click();
    },
  },
  {
    name: 'dialog-pins',
    path: channel,
    ready: feedReady,
    open: async (page) => {
      await moreActions(page, 'Build times since the cache change', de('Pin to the channel'));
      // The receipt goes by itself; it would stand over the phone's header.
      const receipt = page.getByText(de('Pinned to the channel'));
      await expect(receipt).toBeVisible();
      await expect(receipt).toBeHidden({ timeout: 20_000 });
      // The header's quick icon, whose name begins with its count.
      await header(page)
        .getByRole('button', { name: /^\d+ angeheftete Nachricht/ })
        .click();
    },
  },
  {
    name: 'dialog-forward',
    path: channel,
    ready: feedReady,
    open: (page) => moreActions(page, 'Build times since the cache change', de('Forward…')),
  },
  {
    name: 'dialog-reaction',
    path: channel,
    ready: feedReady,
    open: async (page) => {
      const m = message(page, 'Build times since the cache change');
      await m.hover();
      await m
        .getByRole('button', { name: de('Add a reaction') })
        .first()
        .click();
    },
  },
  {
    name: 'dialog-lightbox',
    path: channel,
    ready: feedReady,
    open: async (page) => {
      await feed(page)
        .getByRole('button', { name: de('Show {{name}} larger', { name: 'build-times.png' }) })
        .click();
    },
  },
  {
    name: 'dialog-pdf-viewer',
    path: channel,
    ready: feedReady,
    open: async (page) => {
      await feed(page)
        .getByRole('button', { name: /^release-checklist-v0\.4\.pdf/ })
        .click();
    },
  },
  {
    name: 'dialog-profile-card',
    path: channel,
    ready: feedReady,
    open: async (page) => {
      await feed(page).getByRole('button', { name: 'Bob', exact: true }).first().click();
    },
  },
  {
    name: 'dialog-send-later',
    path: channel,
    ready: feedReady,
    open: async (page) => {
      // The composer's tools are in its "+".
      await page.getByRole('button', { name: de('Add'), exact: true }).click();
      await page.getByRole('button', { name: de('Send later…') }).click();
      await page.getByRole('menuitem', { name: de('Choose a time…') }).click();
    },
  },
  {
    name: 'dialog-switcher',
    path: () => '/',
    open: async (page) => {
      await page.keyboard.press('ControlOrMeta+k');
    },
  },
  {
    name: 'dialog-new-section',
    path: () => '/',
    open: async (page) => {
      await nav(page)
        .getByRole('button', { name: de('New section') })
        .click();
    },
  },
  {
    name: 'dialog-status',
    path: () => '/',
    open: async (page) => {
      await nav(page).getByRole('button', { name: 'Ada Admin', exact: true }).click();
      await page.getByRole('menuitem', { name: de('Set a status') }).click();
    },
  },
  {
    name: 'dialog-notifications',
    path: () => '/',
    open: async (page) => {
      // The bell, named "Activity" with what it counts.
      await page.getByRole('button', { name: new RegExp(`^${de('Activity')}(,|$)`) }).click();
    },
  },
  {
    name: 'dialog-entry',
    path: generalRecord,
    open: async (page) => {
      // An entry opens by its text, as a record's row does.
      await page
        .getByRole('region', { name: de('Action items') })
        .getByRole('heading', { level: 3 })
        .getByRole('button')
        .first()
        .click();
    },
  },
  {
    name: 'dialog-make-private',
    path: details,
    open: async (page) => {
      await page.getByRole('button', { name: de('Make private') }).click();
    },
  },
  {
    // The mock's session is from a sign-in long ago: deleting one's
    // account asks to confirm it's you.
    name: 'dialog-confirm-its-you',
    path: () => '/settings/privacy',
    open: async (page) => {
      const remove = de('Delete my account');
      await page.getByRole('button', { name: remove }).click();
      await page
        .getByRole('dialog', { name: de('Delete your account for good?') })
        .getByRole('button', { name: remove })
        .click();
      await expect(page.getByRole('dialog', { name: de("Confirm it's you") })).toBeVisible();
    },
  },
  {
    name: 'dialog-delete-draft',
    path: () => '/drafts',
    open: async (page) => {
      await page
        .getByRole('button', { name: de('Delete'), exact: true })
        .first()
        .click();
    },
  },
];
