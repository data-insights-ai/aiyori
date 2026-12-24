// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import type { Ids, Screen } from './screen';
import { german as de, germanPattern } from './texts';
import { agentScreens } from './agentScreens';
import { templateScreens } from './templateScreens';
import { workflowScreens } from './workflowScreens';

export type { Ids, Screen } from './screen';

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
  'ai/rules',
  'ai/providers',
  'ai/templates',
  'connectors',
  'workflows',
  'groups',
  'privacy',
  'encryption',
];
const admin = [
  'people',
  'workspace',
  'sign-on',
  'agents',
  'limits',
  'retention',
  'documents',
  'data-sets',
  'labels',
  'workflows',
  'imports',
  'ai/rules',
  'ai/connectors',
  'ai/providers',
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
// The record's seed is in #general (src/features/memory/mocks/memory.ts).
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

/** The composer's new poll, with every field shown and a problem marked
 * on its field. */
async function newPoll(page: Page) {
  await page.getByRole('button', { name: de('Add'), exact: true }).click();
  await page.getByRole('button', { name: de('Poll…') }).click();
  await page.getByRole('checkbox', { name: de('Close at a set time') }).check();
  await page.getByRole('button', { name: de('Post poll') }).click();
}

/** A new document with a heading, a list, a callout and a table. */
async function emptyDocument(page: Page) {
  await page.getByRole('button', { name: de('Add'), exact: true }).click();
  await page.getByRole('button', { name: de('Document…') }).click();
  await page.getByRole('dialog').getByRole('textbox').fill('Release 0.6');
  await page.keyboard.press('Enter');
  await page
    .getByRole('textbox', { name: de('Text of {{title}}', { title: 'Release 0.6' }) })
    .click();
}

async function liveBlocks(page: Page) {
  await emptyDocument(page);
  const add = async (kind: string) => {
    await page.getByRole('button', { name: de('Insert live data') }).click();
    await page.getByRole('menuitem', { name: de(kind) }).click();
  };
  const show = async () => {
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: de('Show'), exact: true }).click();
    await dialog.waitFor({ state: 'hidden' });
  };
  await add('Record entries');
  await show();
  await add('Answers from messages');
  await page.getByRole('dialog').getByRole('textbox').first().fill('migration');
  await show();
}

async function newDocument(page: Page) {
  await emptyDocument(page);
  await page.keyboard.type('## Agenda\n- Review\nRelease\n\n> Before Friday\n\n');
  await page.getByRole('button', { name: de('Callout') }).click();
  await page.keyboard.type('Ask first\n\n');
  await page.getByRole('button', { name: de('Table') }).click();
  await page.getByRole('menuitem', { name: de('Insert a table') }).click();
  await page.keyboard.type('Step');
}

/** Every route, every tab and every dialog, in German. */
export const screens: Screen[] = [
  { name: 'sign-in', path: () => '/sign-in', signedOut: true },
  { name: 'join', path: () => '/join#mock-invite', signedOut: true },
  { name: 'inbox', path: () => '/' },
  // Activity with Waiting for you on top; on a phone '/' is the chats.
  { name: 'activity', path: () => '/activity' },
  { name: 'channels', path: () => '/channels' },
  { name: 'not-found', path: () => '/no-such-page' },
  { name: 'channel-missing', path: () => '/channels/0193a5d0-0000-7000-9000-0000000000ff' },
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
    name: 'dialog-skill-proposal',
    path: () => '/activity',
    open: async (page) => {
      await page.getByRole('button', { name: /release-notes/ }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
    },
  },
  { name: 'details-about', path: details },
  {
    // On a phone the details show the list of sections; this is the About
    // section itself, scrolled to the channel's danger panel at its end.
    name: 'details-about-section',
    path: detailsTab('about'),
    shown: async (page) => {
      // The section renders again as its queries settle, which can take
      // the panel out of the page while it scrolls.
      await expect(async () => {
        await page.getByRole('region', { name: de('Danger zone') }).scrollIntoViewIfNeeded();
      }).toPass();
    },
  },
  { name: 'details-members', path: detailsTab('members') },
  { name: 'details-files', path: detailsTab('files') },
  { name: 'details-record', path: generalRecord },
  ...agentScreens,
  ...workflowScreens,
  ...templateScreens,
  { name: 'details-meetings', path: detailsTab('meetings') },
  { name: 'details-agents', path: detailsTab('agents') },
  { name: 'details-documents', path: detailsTab('documents') },
  { name: 'details-data-sets', path: detailsTab('data-sets') },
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
      await expect(receipt).toBeHidden();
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
  { name: 'document', path: channel, ready: feedReady, open: newDocument },
  { name: 'live-blocks', path: channel, ready: feedReady, open: liveBlocks },
  { name: 'polls', path: (ids) => `/channels/${ids.polls}`, ready: feedReady },
  {
    name: 'dialog-poll',
    path: (ids) => `/channels/${ids.polls}`,
    ready: feedReady,
    open: newPoll,
    // The phone lays out its own composer, whose "+" opens anew.
    shown: async (page) => {
      if (!(await page.getByRole('dialog', { name: de('New poll') }).isVisible()))
        await newPoll(page);
    },
  },
  {
    name: 'dialog-close-poll',
    path: (ids) => `/channels/${ids.polls}`,
    ready: feedReady,
    open: async (page) => {
      await feed(page)
        .getByRole('button', { name: de('Close poll') })
        .first()
        .click();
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
    name: 'dialog-switch-off',
    path: () => '/admin/switches',
    open: async (page) => {
      await page.locator('main').getByRole('switch', { checked: true }).first().click();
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
