// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { dismissToast } from '@data-insights-ai/ui';
import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';

import { mockReleaseHelper } from '../../assistant/mocks/assistants';
import { mockMessageFromBob } from '../../chat/mocks/fromBob';
import { mockGroups } from '../../groups/mocks/groups';
import { state as chatState } from '../../chat/mocks/chatState';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockAway } from '../mocks/notify';
import { inboxFrame, inboxPages } from '../testing';
import { notifyMe, notifyState } from '../mocks/notifyState';
import { scrollToEnds } from '../../../test/intersection';
import { recordGets } from '../../../test/requests';
import { mockRealtime } from '../../../mocks/realtime';
import { server } from '../../../mocks/server';
import {
  chatPages,
  chooseChannelAction,
  engineering,
  releaseThread,
  renderChat,
} from '../../chat/testing';
import { features } from '../../../app/features';
import { type FeatureManifest, installFeatures } from '../../slots';

// Signed in as Ada on the mocks (src/features/chat/mocks/chatSeed.ts): a direct message
// from Bob, a reply in the release thread and a keyword match are unread;
// Devika does not want to be disturbed.
/** Ada's direct conversation with Bob alone. */
function withBob() {
  const c = chatState.channels.find((x) => x.directMembers?.length === 2);
  if (!c) throw new Error('no direct conversation with Bob');
  return c.id;
}

const renderAt = (path: string) => renderChat(path, [...chatPages, ...inboxPages], inboxFrame());

test('the inbox lists what needs the person, newest first, each linking to its place', async () => {
  renderAt('/');
  const list = await screen.findByRole('list', { name: 'What needs you' });
  expect(await within(list).findByRole('link', { name: /^Direct message:\s*Bob/ })).toHaveAttribute(
    'href',
    `/channels/${withBob()}`,
  );
  expect(
    within(list).getByRole('link', { name: /^Thread:\s*Thread in #engineering/ }),
  ).toHaveAttribute('href', expect.stringContaining('?thread='));
  expect(
    within(list).getByRole('link', { name: /^Mention:\s*Carla Reyes wrote one of your keywords/ }),
  ).toBeInTheDocument();
  await userEvent.click(screen.getByRole('tab', { name: /^Direct/ }));
  expect(
    within(screen.getByRole('list', { name: 'What needs you' })).getAllByRole('listitem'),
  ).toHaveLength(1);
  expect(screen.queryByText("You're all caught up")).not.toBeInTheDocument();
});

test('an item is marked done on the spot, the focus staying in the list, and Mark all done empties it', async () => {
  renderAt('/');
  const list = await screen.findByRole('list', { name: 'What needs you' });
  const items = await within(list).findAllByRole('listitem');
  const bob = within(list).getByRole('button', { name: 'Mark done: Bob' });
  const row = bob.closest('li');
  const neighbour = (row?.nextElementSibling ?? row?.previousElementSibling)?.querySelector('a');
  await userEvent.click(bob);
  await waitFor(() => {
    expect(within(list).queryByRole('button', { name: 'Mark done: Bob' })).toBeNull();
  });
  expect(within(list).getAllByRole('listitem')).toHaveLength(items.length - 1);
  expect(neighbour).toHaveFocus();
  await userEvent.click(screen.getByRole('button', { name: 'Mark all done' }));
  const caughtUp = await screen.findByText("You're all caught up");
  await waitFor(() => {
    expect(caughtUp.closest('.inbox-caught-up')).toHaveFocus();
  });
});

/** Ada's mention from Bob in #general, with a priority when given. */
function mentionFromBob(text: string, extra?: Parameters<typeof mockMessageFromBob>[2]) {
  const general = chatState.channels[0]?.id ?? '';
  mockMessageFromBob(general, `<@${mockAccounts()[0]?.id ?? ''}> ${text}`, extra);
}

// The seed: an action item, a keyword match, Carla's mention, #general and
// #engineering, two followed threads and Bob's direct message.
test('the bell is Activity in a panel: its count, its items, and Mark all done empties both', async () => {
  renderAt('/');
  const bell = await screen.findByRole('button', { name: 'Activity, 8 to do' });
  expect(await screen.findByRole('tab', { name: 'All 8' })).toBeInTheDocument();
  await userEvent.click(bell);
  const panel = await screen.findByRole('dialog', { name: 'Activity' });
  const list = within(panel).getByRole('list', { name: 'What needs you' });
  expect(within(list).getAllByRole('listitem')).toHaveLength(8);
  expect(
    within(list).getByRole('link', { name: /^Mention:\s*Carla Reyes mentioned you/ }),
  ).toBeInTheDocument();
  expect(within(list).getByRole('link', { name: /^Direct message:\s*Bob/ })).toHaveAttribute(
    'href',
    `/channels/${withBob()}`,
  );
  await userEvent.click(within(list).getByRole('button', { name: 'Mark done: Bob' }));
  expect(await screen.findByRole('button', { name: 'Activity, 7 to do' })).toBeInTheDocument();
  expect(screen.getByRole('tab', { name: 'All 7' })).toBeInTheDocument();
  await userEvent.click(within(panel).getByRole('button', { name: 'Mark all done' }));
  expect(await screen.findByRole('button', { name: 'Activity' })).toBeInTheDocument();
  expect(within(panel).getByText("You're all caught up")).toBeInTheDocument();
});

test('an urgent message says so first in its notification', async () => {
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  mentionFromBob('the build is red', { priority: { level: 'urgent', requestAck: false } });
  await userEvent.click(await screen.findByRole('button', { name: 'Activity, 9 to do' }));
  const panel = await screen.findByRole('dialog', { name: 'Activity' });
  expect(
    within(panel).getByRole('link', { name: /^Mention:\s*Urgent · Bob mentioned you/ }),
  ).toBeInTheDocument();
});

// A direct message keeps no notification: its conversation is in
// Activity already, and its new message alerts from chat's count.
test('a new direct message shows a toast and keeps no notification', async () => {
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  const kept = notifyState.notifications.length;
  mockMessageFromBob(withBob(), 'Are you there?');
  expect(
    await screen.findByText('New message from Bob', { selector: '.di-toast-title' }),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Activity, 8 to do' })).toBeInTheDocument();
  expect(notifyState.notifications).toHaveLength(kept);
});

// A channel does not count its unread messages (ADR 0032): each new one
// alerts as the channel's newest position rises, also while it is unread
// already, as #engineering is in the seed.
test('each new message in an unread channel alerts where the level is all', async () => {
  notifyState.settings.level = 'all';
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  const alerts = () => screen.queryAllByText(/^New message in/, { selector: '.di-toast-title' });
  mockMessageFromBob(engineering, 'first');
  await waitFor(() => {
    expect(alerts()).toHaveLength(1);
  });
  // A toast replaces the one shown: the first goes, and the second
  // message brings a new one.
  act(() => {
    dismissToast();
  });
  expect(alerts()).toHaveLength(0);
  mockMessageFromBob(engineering, 'second');
  await waitFor(() => {
    expect(alerts()).toHaveLength(1);
  });
});

// The list and the inbox follow the conversations' positions (ADR 0032): a
// new message in a channel asks syncChanges what moved and refetches that
// channel's entry, not the list of conversations nor the inbox.
// A burst in a busy channel costs a sync a window, and the channel's entry
// is patched from its head, not read again: unread, and active now, as
// the inbox shows it (ADR 0032).
test('fifty new messages cost one sync and no read of the conversation', async () => {
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  const item = () => screen.getByText('#engineering').closest('li');
  expect(item()).toHaveTextContent('Nov 1');
  const { asked, stop } = recordGets();
  for (let i = 0; i < 50; i++) mockMessageFromBob(engineering, `one more ${String(i)}`);
  await waitFor(() => {
    expect(item()).not.toHaveTextContent('Nov 1');
  });
  stop();
  expect(asked.filter((a) => a.startsWith('/sync')).length).toBeLessThanOrEqual(2);
  expect(asked.filter((a) => a.startsWith('/channels'))).toEqual([]);
  expect(asked).not.toContain('/inbox');
});

/** A window without focus that may show browser notifications; shown are
 * their titles. */
function unfocusedWindow() {
  const shown: string[] = [];
  vi.stubGlobal(
    'Notification',
    Object.assign(
      function Shown(title: string) {
        shown.push(title);
      },
      { permission: 'granted' },
    ),
  );
  return { shown, focus: vi.spyOn(document, 'hasFocus').mockReturnValue(false) };
}

// The device's push (slot pushReceivers) decides: when this device gets
// the person's notifications by push, the open window leaves the alert to
// it and shows neither a browser notification nor a toast.
test('a window on a device that gets push leaves the alert to push', async () => {
  const receiver = vi.fn<(pushOn: boolean) => boolean>(() => true);
  installFeatures(
    features.map((f: FeatureManifest) =>
      f.pushReceivers ? { ...f, pushReceivers: [receiver] } : f,
    ),
  );
  const { shown, focus } = unfocusedWindow();
  try {
    renderAt('/');
    await screen.findByRole('button', { name: 'Activity, 8 to do' });
    expect(receiver).toHaveBeenCalledWith(notifyState.settings.push);
    const before = receiver.mock.calls.length;
    mockMessageFromBob(withBob(), 'Are you there?');
    // The page renders again for the message, asking push again; its
    // alert would have come then.
    await waitFor(() => {
      expect(receiver.mock.calls.length).toBeGreaterThan(before);
    });
    expect(shown).toEqual([]);
    expect(screen.queryByText(/^New /, { selector: '.di-toast-title' })).toBeNull();
  } finally {
    focus.mockRestore();
    installFeatures(features);
  }
});

// A window behind others is visible but has no focus: the alert is a
// browser notification, as Slack and WhatsApp Web show it, not a toast.
test('a new direct message in a window without focus shows a browser notification', async () => {
  const { shown, focus } = unfocusedWindow();
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  mockMessageFromBob(withBob(), 'Are you there?');
  await waitFor(() => {
    expect(shown).toContain('New message from Bob');
  });
  expect(
    screen.queryByText('New message from Bob', { selector: '.di-toast-title' }),
  ).not.toBeInTheDocument();
  focus.mockRestore();
});

test('a new reply in a followed thread shows a toast', async () => {
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  mockMessageFromBob(engineering, 'Signed off.', { threadRootId: releaseThread });
  expect(
    await screen.findByText('New reply in a thread in #engineering', {
      selector: '.di-toast-title',
    }),
  ).toBeInTheDocument();
});

test('a live urgent mention keeps its priority in the notification', async () => {
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  mentionFromBob('the build is red', { priority: { level: 'urgent', requestAck: false } });
  await screen.findByRole('button', { name: 'Activity, 9 to do' });
  expect(notifyState.notifications.at(-1)?.priority).toBe('urgent');
  mentionFromBob('no rush');
  await screen.findByRole('button', { name: 'Activity, 10 to do' });
  expect(notifyState.notifications.at(-1)?.priority).toBeUndefined();
});

test('do not disturb holds alerts back, and others see it', async () => {
  renderAt('/settings/notifications');
  // The bar's do not disturb is a moon whether it is on or off, never a bell.
  const paused = await screen.findByRole('button', { name: 'Pause notifications' });
  expect(paused.querySelector('.lucide-moon')).not.toBeNull();
  await userEvent.click(await screen.findByRole('button', { name: 'For 1 hour' }));
  expect(await screen.findByText(/Do not disturb is on until/)).toBeInTheDocument();
  const on = screen.getByRole('button', { name: /^Do not disturb until/ });
  expect(on.querySelector('.lucide-moon')).not.toBeNull();
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  mentionFromBob('quiet please');
  mockMessageFromBob(withBob(), 'Quiet please');
  await screen.findByRole('button', { name: 'Activity, 9 to do' });
  expect(notifyState.notifications.at(-1)?.silencedBy).toBe('doNotDisturb');
  expect(screen.queryByText(/Bob mentioned you|New message from Bob/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Resume notifications' }));
  expect(await screen.findByText('Notifications alert as set below.')).toBeInTheDocument();
});

test('the settings save the levels, the sound and keywords', async () => {
  renderAt('/settings/notifications');
  const what = within(await screen.findByRole('region', { name: 'What notifies you' }));
  await userEvent.click(what.getByRole('button', { name: 'Edit' }));
  await userEvent.click(what.getByRole('radio', { name: /All new messages/ }));
  await userEvent.selectOptions(
    what.getByLabelText('Push notifications to my phone or closed browser'),
    'nothing',
  );
  await userEvent.click(what.getByRole('switch', { name: /Play a sound/ }));
  const keywords = what.getByLabelText('Keywords');
  await userEvent.clear(keywords);
  await userEvent.type(keywords, 'release, Deploy');
  await userEvent.click(what.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(notifyState.settings.keywords).toEqual(['release', 'deploy']);
  });
  expect(notifyState.settings.level).toBe('all');
  expect(notifyState.settings).toMatchObject({ pushLevel: 'nothing', sound: false });
  expect(await what.findByText('release, deploy')).toBeInTheDocument();
});

test('a conversation can ignore mentions of everyone and be muted from its header, and members show do not disturb', async () => {
  renderAt(`/channels/${engineering}`);
  await chooseChannelAction('#engineering', /Ignore mentions of everyone/);
  await waitFor(() => {
    expect(notifyState.settings.channels).toEqual([
      expect.objectContaining({ ignoreBroadcasts: true }),
    ]);
  });
  await chooseChannelAction('#engineering', 'Mute');
  await waitFor(() => {
    expect(notifyState.settings.channels).toEqual([
      expect.objectContaining({ muted: true, ignoreBroadcasts: true }),
    ]);
  });
  const muted = await within(screen.getByRole('heading', { level: 1 })).findByText('Muted');
  // A muted conversation's mark is no bell: the bell is Activity.
  expect(muted.querySelector('.lucide-volume-x')).not.toBeNull();
  await userEvent.click(screen.getByRole('button', { name: /^\d+ members$/ }));
  const dialog = await screen.findByRole('dialog', { name: 'Members of #engineering' });
  expect(await within(dialog).findByText('Do not disturb')).toBeInTheDocument();
  mockAway(mockAccounts()[3]?.id ?? '', false);
  await waitFor(() => {
    expect(within(dialog).queryByText('Do not disturb')).not.toBeInTheDocument();
  });
});

test('a mention of everyone alerts from its own count, a personal one from its notification', async () => {
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  const general = chatState.channels[0]?.id ?? '';
  mentionFromBob('can you check?');
  expect(
    await screen.findByText('Bob mentioned you', { selector: '.di-toast-title' }),
  ).toBeInTheDocument();
  mockMessageFromBob(general, '<@channel> lunch at noon?');
  expect(
    await screen.findByText('Everyone in #general was mentioned', { selector: '.di-toast-title' }),
  ).toBeInTheDocument();
  // The personal mention never counted as one of everyone: one such toast.
  expect(
    screen.getAllByText('Everyone in #general was mentioned', { selector: '.di-toast-title' }),
  ).toHaveLength(1);
  expect(screen.getByRole('button', { name: 'Activity, 9 to do' })).toBeInTheDocument();
});

test('a conversation that ignores mentions of everyone raises no toast for one', async () => {
  const general = chatState.channels[0]?.id ?? '';
  notifyState.settings.channels = [{ channelId: general, muted: false, ignoreBroadcasts: true }];
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  mockMessageFromBob(general, '<@channel> lunch at noon?');
  mentionFromBob('can you check?');
  expect(
    await screen.findByText('Bob mentioned you', { selector: '.di-toast-title' }),
  ).toBeInTheDocument();
  expect(
    screen.queryByText('Everyone in #general was mentioned', { selector: '.di-toast-title' }),
  ).not.toBeInTheDocument();
});

// Reading #engineering marks it and Carla's mention read; a reply in its
// release thread shows there, so it raises no toast.
test('a reply in the open conversation raises no toast', async () => {
  renderAt(`/channels/${engineering}`);
  await screen.findByRole('button', { name: 'Activity, 6 to do' });
  mockMessageFromBob(engineering, 'Signed off.', { threadRootId: releaseThread });
  await waitFor(() => {
    expect(chatState.messages.at(-1)?.markdown).toBe('Signed off.');
  });
  expect(
    screen.queryByText('New reply in a thread in #engineering', { selector: '.di-toast-title' }),
  ).not.toBeInTheDocument();
});

test('appearing offline is a setting beside do not disturb', async () => {
  renderAt('/settings/notifications');
  await userEvent.click(await screen.findByRole('switch', { name: 'Appear offline' }));
  expect(
    await screen.findByText('Everyone else sees you offline, also while you are here.'),
  ).toBeInTheDocument();
  expect(notifyState.settings.appearOffline).toBe(true);
  await userEvent.click(screen.getByRole('switch', { name: 'Appear offline' }));
  expect(
    await screen.findByText('People you share a conversation with see when you are online.'),
  ).toBeInTheDocument();
});

// A poll's reminder waits beside them, naming the poll's sender.
test('the inbox tells an answer that waits for the person from one that failed', async () => {
  const helper = mockReleaseHelper()?.id ?? '';
  const where = { channelId: engineering, messageId: releaseThread, actorId: helper };
  notifyMe('assistant', { ...where, answer: 'waiting' });
  notifyMe('assistant', { ...where, answer: 'failed' });
  notifyMe('poll', where);
  renderAt('/');
  await userEvent.click(await screen.findByRole('tab', { name: /^Reminders and tasks/ }));
  const assistants = screen.getByRole('list', { name: 'What needs you' });
  expect(
    await within(assistants).findByRole('link', {
      name: /Release Helper is waiting for your answer/,
    }),
  ).toBeInTheDocument();
  expect(
    within(assistants).getByRole('link', { name: /Release Helper could not answer/ }),
  ).toBeInTheDocument();
  expect(
    within(assistants).getByRole('link', { name: /Release Helper asks for your vote/ }),
  ).toBeInTheDocument();
});

// A mention in a direct conversation is a notification and raises the
// conversation's unread count too: it alerts once, not twice. A window
// without focus shows each alert as a browser notification, which counts
// them all (a toast replaces the one before).
test('a mention in a direct conversation alerts once', async () => {
  const { shown, focus } = unfocusedWindow();
  renderAt('/');
  await screen.findByRole('button', { name: 'Activity, 8 to do' });
  mockMessageFromBob(withBob(), `<@${mockAccounts()[0]?.id ?? ''}> are you there?`);
  await screen.findByRole('button', { name: 'Activity, 9 to do' });
  // The conversation's count rose too: Activity shows its second message.
  expect(
    await screen.findByRole('link', { name: /^Direct message:\s*Bob.*2 new/ }),
  ).toBeInTheDocument();
  await waitFor(() => {
    expect(shown).toHaveLength(1);
  });
  focus.mockRestore();
  vi.unstubAllGlobals();
});

test("the app's icon shows how many items ask for the person, and nothing after signing out", async () => {
  const app = {
    setAppBadge: vi.fn(() => Promise.resolve()),
    clearAppBadge: vi.fn(() => Promise.resolve()),
  };
  Object.assign(navigator, app);
  onTestFinished(() => {
    for (const name of Object.keys(app)) Reflect.deleteProperty(navigator, name);
  });
  renderAt('/');
  // The bell's, but channels that are only unread.
  const list = await screen.findByRole('list', { name: 'What needs you' });
  await screen.findByRole('tab', { name: 'All 8' });
  const unread = within(list).queryAllByRole('link', { name: /^Channel:/ }).length;
  await waitFor(() => {
    expect(app.setAppBadge).toHaveBeenLastCalledWith(8 - unread);
  });
  expect(unread).toBeGreaterThan(0);
  expect(app.clearAppBadge).not.toHaveBeenCalled();
  // A push changed it meanwhile: the page sets its own, although unchanged.
  app.setAppBadge.mockClear();
  document.dispatchEvent(new Event('visibilitychange'));
  expect(app.setAppBadge).toHaveBeenCalledExactlyOnceWith(8 - unread);
  mockRealtime.emit(`user:${mockAccounts()[0]?.id ?? ''}`, { type: 'notification.changed' });
  await waitFor(() => {
    expect(app.setAppBadge.mock.calls.length).toBeGreaterThan(1);
  });
  expect(app.setAppBadge).toHaveBeenLastCalledWith(8 - unread);
  cleanup();
  expect(app.clearAppBadge).toHaveBeenCalledOnce();
});

test('the Activity tab counts what the page lists under All', async () => {
  renderAt('/');
  const all = await screen.findByRole('tab', { name: /^All \d+$/ });
  const count = /\d+$/.exec(all.textContent)?.[0];
  expect(screen.getByText(`Activity badge: ${count ?? ''}`)).toBeInTheDocument();
});

test('a skill proposal names the assistant that proposed it and leads to Waiting for you', async () => {
  notifyMe('skillProposal', { actorId: mockReleaseHelper()?.id ?? '' });
  renderAt('/');
  await userEvent.click(await screen.findByRole('tab', { name: /^Reminders and tasks/ }));
  const list = screen.getByRole('list', { name: 'What needs you' });
  expect(
    await within(list).findByRole('link', {
      name: /Release Helper proposes a skill for you to review/,
    }),
  ).toHaveAttribute('href', '/activity');
});

test('a linked group that took the person out names the group, under Channels', async () => {
  const backend = mockGroups().find((g) => g.handle === 'backend')?.id ?? '';
  notifyMe('groupLeft', { channelId: engineering, subject: { kind: 'group', id: backend } });
  renderAt('/');
  await userEvent.click(await screen.findByRole('tab', { name: /^Channels/ }));
  const list = screen.getByRole('list', { name: 'What needs you' });
  expect(
    await within(list).findByRole('link', { name: /You left with @backend/ }),
  ).toBeInTheDocument();
});

test.each([
  ['workflowPaused', /A workflow paused/],
  ['workflowRunFailed', /A run of a workflow you own failed/],
  ['workflowConfirm', /A workflow waits for you to confirm its calls/],
] as const)(
  'a %s notice without a channel names Workflows and leads to the activity',
  async (source, title) => {
    notifyMe(source, { subject: { kind: 'workflow', id: crypto.randomUUID() } });
    renderAt('/');
    const list = await screen.findByRole('list', { name: 'What needs you' });
    const [link] = await within(list).findAllByRole('link', { name: title });
    expect(link).toHaveAttribute('href', '/activity');
    const row = link?.closest('li');
    if (!row) throw new Error('no row');
    expect(within(row).getByText(/^Workflows\b/)).toBeInTheDocument();
  },
);

test.each([
  ['workflowPaused', /A workflow paused/],
  ['workflowRunFailed', /A run of a workflow you own failed/],
  ['workflowConfirm', /A workflow waits for you to confirm its calls/],
] as const)(
  'a %s notice of a channel leads to the workflow on its Workflows tab',
  async (source, title) => {
    const workflow = crypto.randomUUID();
    notifyMe(source, { channelId: engineering, subject: { kind: 'workflow', id: workflow } });
    renderAt('/');
    const list = await screen.findByRole('list', { name: 'What needs you' });
    const [link] = await within(list).findAllByRole('link', { name: title });
    expect(link).toHaveAttribute(
      'href',
      `/channels/${engineering}/details/workflows?workflow=${workflow}`,
    );
  },
);

test('An inbox that could not be read says so, and Try again reads it again', async () => {
  server.use(http.get('/api/v1/inbox', () => HttpResponse.error()));
  renderAt('/');
  const retry = await screen.findByRole('button', { name: 'Try again' });
  expect(
    screen.getByText('Aiyori cannot reach the server. It tries again when the connection is back.'),
  ).toBeInTheDocument();
  expect(screen.queryByText('Loading')).not.toBeInTheDocument();
  server.resetHandlers();
  await userEvent.click(retry);
  expect(
    await screen.findByRole('link', {
      name: /^Mention:\s*Carla Reyes wrote one of your keywords/,
    }),
  ).toBeInTheDocument();
});

test('nobody is caught up while the unread threads cannot be read', async () => {
  server.use(
    http.get('/api/v1/inbox', () =>
      HttpResponse.json({
        channels: [],
        directMessages: [],
        mentions: [],
        threads: [],
        notifications: [],
        reactions: [],
      }),
    ),
    http.get('/api/v1/channels', () => HttpResponse.json({ items: [] })),
    http.get('/api/v1/threads', () => HttpResponse.json({ status: 500 }, { status: 500 })),
  );
  renderAt('/');
  expect(await screen.findByRole('button', { name: 'Try again' })).toBeInTheDocument();
  expect(screen.queryByText("You're all caught up")).toBeNull();
});

test('Activity goes on to the next page of unread threads', async () => {
  const known = (await (await fetch('/api/v1/threads?unread=true')).json()) as {
    items: { root: { id: string } }[];
  };
  server.use(
    http.get('/api/v1/threads', ({ request }) => {
      const more = new URL(request.url).searchParams.has('cursor');
      return HttpResponse.json(
        more
          ? { items: known.items.slice(1) }
          : { items: known.items.slice(0, 1), nextCursor: 'p2' },
      );
    }),
  );
  renderAt('/');
  expect(await screen.findByRole('tab', { name: 'Threads 1' })).toBeInTheDocument();
  scrollToEnds();
  expect(
    await screen.findByRole('tab', { name: `Threads ${String(known.items.length)}` }),
  ).toBeInTheDocument();
});
