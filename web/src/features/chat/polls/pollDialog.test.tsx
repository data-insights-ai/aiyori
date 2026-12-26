// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockMeAs } from '../../identity/mocks/identity';
import { type ComposerContext, composerActions, preloadSlots } from '../../slots';
import { resetWorkspaceMock } from '../../workspace/mocks/workspace';
import { state } from '../mocks/chatState';
import { forms } from '../mocks/formState';
import { engineering, general, openAdd, releaseThread, renderChat, renderPage } from '../testing';
import { pollAction } from './pollAction';
import { PollDialog } from './PollDialog';

// The dialog that starts a poll, from the composer's "+" in #general,
// signed in as Ada, an admin.

async function openDialog() {
  renderChat(`/channels/${general}`);
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Poll…' }));
  return within(await screen.findByRole('dialog', { name: 'New poll' }));
}

/** Puts text into a field at once, as a paste. */
async function fill(field: HTMLElement, text: string) {
  await userEvent.clear(field);
  await userEvent.click(field);
  await userEvent.paste(text);
}

/** Posts the poll; the dialog closes, and the newest message of #general
 * is the poll. */
async function post(dialog: Awaited<ReturnType<typeof openDialog>>) {
  await userEvent.click(dialog.getByRole('button', { name: 'Post poll' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'New poll' })).not.toBeInTheDocument();
  });
  return state.messages.filter((m) => m.channelId === general).at(-1);
}

test('the options keep to 2 and the workspace’s most, move with buttons, and problems show on their field', async () => {
  resetWorkspaceMock({ pollOptions: 3 });
  const dialog = await openDialog();
  expect(dialog.getByRole('group', { name: /^Options/ })).toHaveAccessibleDescription(
    '2 to 3 options, each once.',
  );
  // Two to start with, which stay.
  expect(dialog.getByRole('button', { name: 'Remove option 1' })).toBeDisabled();
  await userEvent.click(dialog.getByRole('button', { name: 'Add option' }));
  const third = dialog.getByRole('textbox', { name: 'Option 3' });
  expect(third).toHaveFocus();
  expect(dialog.queryByRole('button', { name: 'Add option' })).not.toBeInTheDocument();

  // Nothing written: the question is marked and takes the focus.
  await userEvent.click(dialog.getByRole('button', { name: 'Post poll' }));
  const question = dialog.getByRole('textbox', { name: 'Question' });
  expect(question).toHaveFocus();
  expect(question).toHaveAccessibleDescription('Write the question.');
  expect(question).toBeInvalid();
  await fill(question, 'Where do we meet?');
  await fill(dialog.getByRole('textbox', { name: 'Option 1' }), 'Vienna');
  await fill(dialog.getByRole('textbox', { name: 'Option 2' }), 'Graz');
  await fill(third, 'Vienna');
  await userEvent.click(dialog.getByRole('button', { name: 'Post poll' }));
  expect(third).toHaveFocus();
  expect(third).toHaveAccessibleDescription('This option is there already.');
  await fill(third, 'Linz');

  // Linz to the top by keyboard; at the top its field takes the focus.
  dialog.getByRole('button', { name: 'Move option 3 up' }).focus();
  await userEvent.keyboard('{Enter}');
  expect(dialog.getByRole('button', { name: 'Move option 2 up' })).toHaveFocus();
  await userEvent.keyboard('{Enter}');
  expect(dialog.getByRole('textbox', { name: 'Option 1' })).toHaveFocus();
  expect(dialog.getByRole('textbox', { name: 'Option 1' })).toHaveValue('Linz');
  await userEvent.click(dialog.getByRole('button', { name: 'Remove option 3' }));
  const m = await post(dialog);
  expect(m?.markdown).toBe('Where do we meet?');
  expect(forms.get(m?.id ?? '')?.poll).toEqual({
    multiple: false,
    votes: 'changeable',
    ballot: 'open',
    recordsDecision: true,
  });
  expect(await screen.findByRole('group', { name: 'Where do we meet?' })).toHaveTextContent(
    /Linz.*Vienna/,
  );
});

test('the modes, the times and the decision go with the poll, and a reminder comes before the closing', async () => {
  const dialog = await openDialog();
  await fill(dialog.getByRole('textbox', { name: 'Question' }), 'Who leads the retro?');
  await fill(dialog.getByRole('textbox', { name: 'Option 1' }), 'Ada');
  await fill(dialog.getByRole('textbox', { name: 'Option 2' }), 'Bob');
  await userEvent.click(dialog.getByRole('radio', { name: 'Several options' }));
  await userEvent.click(dialog.getByRole('radio', { name: /^Final/ }));
  await userEvent.click(dialog.getByRole('radio', { name: /^Anonymous/ }));
  await userEvent.click(dialog.getByRole('checkbox', { name: /^Close at a set time/ }));
  await userEvent.click(dialog.getByRole('checkbox', { name: /^Remind who has not voted/ }));
  const decision = dialog.getByRole('checkbox', { name: /^Record the outcome/ });
  expect(decision).toBeChecked();
  await userEvent.click(decision);

  // The closing starts a day ahead, the reminder half a day: in order. A
  // reminder after the closing is marked on its time.
  const times = dialog.getAllByRole('group', { name: /Time/ });
  expect(times).toHaveLength(2);
  const remindDay = dialog.getAllByRole('group', { name: /Day/ })[1];
  if (!remindDay) throw new Error('no day');
  const year = within(remindDay).getByRole('spinbutton', { name: /year/i });
  await userEvent.click(year);
  await userEvent.keyboard('{ArrowUp}');
  await userEvent.click(dialog.getByRole('button', { name: 'Post poll' }));
  expect(dialog.getByText('Choose a time before the poll closes.')).toBeInTheDocument();
  await userEvent.click(year);
  await userEvent.keyboard('{ArrowDown}');
  const poll = forms.get((await post(dialog))?.id ?? '')?.poll;
  expect(poll).toMatchObject({
    multiple: true,
    votes: 'final',
    ballot: 'anonymous',
    recordsDecision: false,
  });
  expect(Date.parse(poll?.remindAt ?? '')).toBeLessThan(Date.parse(poll?.closesAt ?? ''));
  expect(Date.parse(poll?.remindAt ?? '')).toBeGreaterThan(Date.now());
});

test('the "+" offers no poll where only admins create them', async () => {
  resetWorkspaceMock({ pollCreation: 'admins' });
  renderChat(`/channels/${general}`);
  mockMeAs('member');
  const add = await openAdd();
  expect(add.getByRole('button', { name: /Attach/ })).toBeInTheDocument();
  expect(add.queryByRole('button', { name: 'Poll…' })).not.toBeInTheDocument();
});

test('a poll from a thread goes into the thread, and to the channel too when the reply does', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const thread = await screen.findByRole('region', { name: 'Thread' });
  await within(thread).findByRole('textbox', { name: 'Message the thread' });
  await userEvent.click(within(thread).getByRole('button', { name: 'Also send to #engineering' }));
  await userEvent.click((await openAdd(thread)).getByRole('button', { name: 'Poll…' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'New poll' }));
  await fill(dialog.getByRole('textbox', { name: 'Question' }), 'Tag it today?');
  await fill(dialog.getByRole('textbox', { name: 'Option 1' }), 'Yes');
  await fill(dialog.getByRole('textbox', { name: 'Option 2' }), 'No');
  await userEvent.click(dialog.getByRole('button', { name: 'Post poll' }));
  await waitFor(() => {
    expect(state.messages.at(-1)).toMatchObject({
      markdown: 'Tag it today?',
      threadRootId: releaseThread,
      alsoInChannel: true,
    });
  });
});

/** What the composer offers its actions, in #general, as a new message. */
const context = (external: boolean): ComposerContext => ({
  channelId: general,
  threadRootId: undefined,
  fieldId: 'field',
  text: '',
  replaceText: () => undefined,
  revise: () => undefined,
  undo: () => undefined,
  insertion: () => ({ set: () => undefined, end: () => undefined }),
  alsoInChannel: false,
  priority: undefined,
  external,
  localCommand: () => undefined,
  sending: false,
  kept: {
    text: () => '',
    replace: () => undefined,
    unsent: () => '',
    settled: () => Promise.resolve(),
  },
});

test('"Poll…" is not offered while Send sends an email, which leaves Aiyori', async () => {
  const Tools = ({ external }: { external: boolean }) => (
    <>{pollAction(context(external)).button?.({ files: 0 })}</>
  );
  renderPage(() => (
    <>
      <section aria-label="posts">
        <Tools external={false} />
      </section>
      <section aria-label="mails">
        <Tools external />
      </section>
    </>
  ));
  const posts = await screen.findByRole('region', { name: 'posts' });
  expect(await within(posts).findByRole('button', { name: 'Poll…' })).toBeInTheDocument();
  expect(
    within(screen.getByRole('region', { name: 'mails' })).queryByRole('button', { name: 'Poll…' }),
  ).not.toBeInTheDocument();
});

test('an end-to-end encrypted channel’s composer runs the poll action too', async () => {
  await preloadSlots();
  expect(composerActions(false)).toContain(pollAction);
  expect(composerActions(true)).toContain(pollAction);
});

test('a sealed poll’s anonymous ballot closes at a set time, and no sealed poll reminds or records a decision', async () => {
  const channel = state.channels.find((c) => c.id === general);
  if (!channel) throw new Error('no #general');
  channel.encrypted = true;
  try {
    renderPage(() => (
      <PollDialog
        channelId={general}
        thread={undefined}
        most={20}
        onClose={vi.fn()}
        onDone={vi.fn()}
      />
    ));
    const dialog = within(await screen.findByRole('dialog', { name: 'New poll' }));
    const anonymous = await dialog.findByRole('radio', { name: /Anonymous/ });
    expect(anonymous).toHaveAccessibleDescription(/not even the server/);
    const closes = dialog.getByRole('checkbox', { name: /Close at a set time/ });
    expect(closes).not.toBeChecked();
    await userEvent.click(anonymous);
    expect(closes).toBeChecked();
    expect(closes).toBeDisabled();
    expect(closes).toHaveAccessibleDescription(/15 minutes to 30 days/);
    expect(dialog.queryByText('Remind who has not voted')).not.toBeInTheDocument();
    expect(dialog.queryByText('Record the outcome as a decision')).not.toBeInTheDocument();
  } finally {
    channel.encrypted = false;
  }
});
