// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../mocks/http';
import { mockAccounts, mockMeAs } from '../../features/identity/mocks/identity';
import { mockRealtime } from '../../mocks/realtime';
import { server } from '../../mocks/server';
import { renderApp } from '../testing';

/** The navigation's groups, each with its links. */
function groupsOf(nav: HTMLElement) {
  return within(nav)
    .getAllByRole('group')
    .map((g) => [
      g.getAttribute('aria-labelledby') &&
        document.getElementById(g.getAttribute('aria-labelledby') ?? '')?.textContent,
      within(g)
        .getAllByRole('link')
        .map((l) => l.textContent),
    ]);
}

test('the settings name their sections in groups, and the first one opens beside them', async () => {
  const router = renderApp('/settings');
  expect(await screen.findByRole('heading', { name: 'Settings', level: 1 })).toBeInTheDocument();
  expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
  const nav = screen.getByRole('navigation', { name: 'Settings sections' });
  expect(groupsOf(nav)).toEqual([
    [
      'Account',
      ['Profile', 'Preferences', 'Notifications', 'Agents', 'AI', 'Connectors', 'Workflows'],
    ],
    ['Workspace', ['Groups', 'Custom emoji']],
    ['Security and privacy', ['Devices', 'API keys', 'Privacy', 'Encryption']],
  ]);
  // The page's own address shows the first section on a wide page.
  expect(within(nav).getByRole('link', { name: 'Profile' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  expect(await screen.findByRole('region', { name: 'Profile' })).toBeInTheDocument();

  await userEvent.click(within(nav).getByRole('link', { name: 'Devices' }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/settings/devices');
  });
  expect(await screen.findByRole('region', { name: 'Devices' })).toBeInTheDocument();
  expect(screen.getByRole('heading', { name: 'Devices', level: 2 })).toBeInTheDocument();
  // The same navigation, with the focus on the link clicked.
  expect(nav).toBeInTheDocument();
  expect(within(nav).getByRole('link', { name: 'Devices' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  expect(within(nav).getByRole('link', { name: 'Devices' })).toHaveFocus();
  // A narrow page shows a way back to the navigation.
  expect(screen.getByRole('link', { name: 'All settings' })).toHaveAttribute('href', '/settings');
  router.history.back();
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/settings');
  });
});

test('the administration opens at People, and the sidebar names only its two pages of sections', async () => {
  renderApp('/admin');
  expect(
    await screen.findByRole('heading', { name: 'Administration', level: 1 }),
  ).toBeInTheDocument();
  const nav = screen.getByRole('navigation', { name: 'Administration sections' });
  expect(groupsOf(nav)).toEqual([
    [
      'Organization',
      [
        'People',
        'Agents',
        'Limits',
        'Workspace',
        'Single sign-on',
        'Internal hosts',
        'Kill switches',
        'Provisioning (SCIM)',
        'Channel labels',
        'Retention',
        'Workflows',
        'Import from Mattermost',
        'AI',
      ],
    ],
    [
      'Integrations and audit',
      [
        'Slash commands',
        'Google Workspace',
        'Meeting tools',
        'GIF search',
        'Dictation',
        'Malware scanning',
        'Audit log',
      ],
    ],
  ]);
  expect(await screen.findByRole('region', { name: 'People' })).toBeInTheDocument();
  const sidebar = screen.getByRole('navigation', { name: 'Workspace' });
  expect(within(sidebar).getByRole('link', { name: 'Administration' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  for (const gone of ['Devices', 'API keys', 'Audit log', 'Integrations', 'Your profile'])
    expect(within(sidebar).queryByRole('link', { name: gone })).not.toBeInTheDocument();
});

test('Administration → AI is one section whose pages each have an address', async () => {
  const router = renderApp('/admin');
  const nav = await screen.findByRole('navigation', { name: 'Administration sections' });
  await userEvent.click(within(nav).getByRole('link', { name: 'AI' }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/admin/ai/rules');
  });
  const ai = await screen.findByRole('region', { name: 'AI' });
  const pages = within(ai).getByRole('navigation', { name: 'Pages of AI' });
  expect(
    within(pages)
      .getAllByRole('link')
      .map((l) => l.textContent),
  ).toEqual(['Rules for agents', 'Connectors', 'AI providers and usage']);
  await userEvent.click(within(pages).getByRole('link', { name: 'Connectors' }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/admin/ai/connectors');
  });
  expect(within(pages).getByRole('link', { name: 'Connectors' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  // The section stays the one open in the navigation.
  expect(within(nav).getByRole('link', { name: 'AI' })).toHaveAttribute('aria-current', 'page');
  expect(screen.getByRole('heading', { name: 'AI', level: 2 })).toBeInTheDocument();
});

test('Settings → Agents holds the assistants and the service accounts, and their old addresses lead there', async () => {
  const router = renderApp('/settings/ai/assistants');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/settings/agents');
  });
  const agents = await screen.findByRole('region', { name: 'Agents' });
  expect(await within(agents).findByRole('button', { name: 'New assistant' })).toBeInTheDocument();
  expect(
    await within(agents).findByRole('button', { name: 'New service account' }),
  ).toBeInTheDocument();
  router.history.push('/settings/service-accounts');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/settings/agents');
  });
});

test('Administration → Agents holds every assistant and service account, and their old addresses lead there', async () => {
  const router = renderApp('/admin/ai/assistants');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/admin/agents');
  });
  const agents = await screen.findByRole('region', { name: 'Agents' });
  expect(
    await within(agents).findByRole('switch', { name: /People may ask agents/ }),
  ).toBeInTheDocument();
  expect(await within(agents).findByRole('tab', { name: "People's" })).toBeInTheDocument();
  expect(within(agents).getByRole('button', { name: 'New assistant' })).toBeInTheDocument();
  expect(within(agents).getByRole('button', { name: 'New service account' })).toBeInTheDocument();
  expect(within(agents).getByRole('heading', { name: 'Invocations' })).toBeInTheDocument();
  router.history.push('/admin/service-accounts');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/admin/agents');
  });
});

test.each(['/settings/agents', '/admin/agents'])(
  '%s lists the assistants before the service accounts',
  async (path) => {
    renderApp(path);
    const agents = await screen.findByRole('region', { name: 'Agents' });
    const assistants = await within(agents).findByRole('button', { name: 'New assistant' });
    const accounts = await within(agents).findByRole('button', { name: 'New service account' });
    const order = assistants.compareDocumentPosition(accounts);
    expect(order & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  },
);

// What Aiyori enforces only for an agent it runs (taint, confirmations,
// trust rules, held answers; ADR 0040) is never offered for an outside
// one: its record holds its keys, webhook, envelope opt-in and log.
const hostedOnly = /Runs in Aiyori|Rules|Skills|Confirm|Trust|Always allow|Review|Held|Taint/i;

test('an outside agent’s record on Administration → Agents shows no hosted-only control', async () => {
  renderApp('/admin/agents');
  const agents = await screen.findByRole('region', { name: 'Agents' });
  await userEvent.click(await within(agents).findByRole('button', { name: /^Research agent/ }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Research agent' }));
  expect(
    await dialog.findByRole('switch', { name: /People may ask this agent where it is no member/ }),
  ).toBeInTheDocument();
  expect(dialog.queryByRole('region', { name: 'Runs in Aiyori' })).not.toBeInTheDocument();
  for (const control of [
    ...dialog.queryAllByRole('button'),
    ...dialog.queryAllByRole('link'),
    ...dialog.queryAllByRole('switch'),
    ...dialog.queryAllByRole('checkbox'),
    ...dialog.queryAllByRole('heading'),
  ])
    expect(control.textContent).not.toMatch(hostedOnly);
});

/** Signs in as Bob, a member; becomes changes his role on the server. */
function signInAsBob() {
  const bob = mockAccounts().find((a) => a.role === 'member');
  if (!bob) throw new Error('the mock has no member');
  let role = bob.role;
  server.use(http.get('/me', ({ response }) => response(200).json({ ...bob, role })));
  return {
    bob,
    becomes: (next: typeof role) => {
      role = next;
    },
  };
}

test('a member who types the administration’s address lands on the settings', async () => {
  signInAsBob();
  const router = renderApp('/admin/audit');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/settings');
  });
  expect(await screen.findByRole('navigation', { name: 'Settings sections' })).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Administration' })).not.toBeInTheDocument();
});

test('a member made an admin gets in, and the sidebar follows a role change live', async () => {
  const { bob, becomes } = signInAsBob();
  const router = renderApp('/settings/devices');
  const sidebar = await screen.findByRole('navigation', { name: 'Workspace' });
  expect(within(sidebar).queryByRole('link', { name: 'Administration' })).not.toBeInTheDocument();

  // The guard asks again before it sends him away on a stale cache.
  becomes('admin');
  await router.navigate({ to: '/admin/workspace' });
  expect(router.state.location.pathname).toBe('/admin/workspace');
  expect(await within(sidebar).findByRole('link', { name: 'Administration' })).toBeInTheDocument();

  // role.changed refetches who he is, without a reload.
  becomes('member');
  mockRealtime.emit(`user:${bob.id}`, { type: 'role.changed', userId: bob.id });
  await waitFor(() => {
    expect(within(sidebar).queryByRole('link', { name: 'Administration' })).not.toBeInTheDocument();
  });
});

test('a compliance account’s administration holds only the legal holds, which no admin sees', async () => {
  const { becomes } = signInAsBob();
  becomes('compliance');
  renderApp('/admin');
  const nav = await screen.findByRole('navigation', { name: 'Administration sections' });
  expect(groupsOf(nav)).toEqual([['Integrations and audit', ['Legal holds']]]);
  expect(await screen.findByRole('region', { name: 'Legal holds' })).toBeInTheDocument();
  expect(
    within(screen.getByRole('navigation', { name: 'Workspace' })).getByRole('link', {
      name: 'Administration',
    }),
  ).toBeInTheDocument();
});

test('a section the person does not see, opened by its address, is named for what it is', async () => {
  renderApp('/admin/legal-holds');
  expect(await screen.findByRole('region', { name: 'Legal holds' })).toBeInTheDocument();
});

/** Whether styles.css hides a section's heading because the collection in
 * it names the same thing (`section:has(.collection.is-part) .section-title`);
 * jsdom applies no stylesheet, so the test matches the rule's selector. */
function steppedBack(heading: HTMLElement) {
  return heading.closest('section:has(.collection.is-part) .section-title') !== null;
}

test.each([
  ['/settings/ai/rules', 'Rules for agents'],
  ['/settings/ai/skill-proposals', 'Skill proposals'],
])('Settings → AI shows its heading and its pages on %s', async (path, page) => {
  renderApp(path);
  const ai = await screen.findByRole('region', { name: 'AI' });
  // The page's list has loaded, so the rule could match.
  await waitFor(() => {
    expect(ai.querySelector('.collection')).not.toBeNull();
  });
  const heading = within(ai).getByRole('heading', { name: 'AI', level: 2 });
  expect(steppedBack(heading)).toBe(false);
  const pages = within(ai).getByRole('navigation', { name: 'Pages of AI' });
  expect(within(pages).getByRole('link', { name: page })).toHaveAttribute('aria-current', 'page');
});

test('a guest has no workflows of their own among the settings', async () => {
  renderApp('/settings');
  // Before the app reads who signed in.
  mockMeAs('guest');
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' });
  // The sections follow the account once it is read as a guest's.
  await waitFor(() => {
    expect(within(nav).queryByRole('link', { name: 'Groups' })).not.toBeInTheDocument();
  });
  expect(within(nav).getByRole('link', { name: 'Profile' })).toBeInTheDocument();
  expect(within(nav).queryByRole('link', { name: 'Workflows' })).not.toBeInTheDocument();
});
