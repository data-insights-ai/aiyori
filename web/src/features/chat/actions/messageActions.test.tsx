// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { Outlet } from '@tanstack/react-router';

import { addMessage, me, state } from '../mocks/chatState';
import { addSystem } from '../mocks/systemMessages';
import { extraState } from '../mocks/chatExtraState';
import { mockCommandAssistant } from '../../assistant/mocks/assistants';
import { keptCommandAnswers } from '../../assistant/mocks/commandAnswers';
import { mockAccounts } from '../../identity/mocks/identity';
import { SignedInTopics } from '../../../realtime/useTopic';
import { MessageRoute } from '../threads/MessageRoute';
import {
  chatPages,
  chooseMessageAction,
  engineering,
  general,
  openMessageMenu,
  releaseThread,
  renderChat,
} from '../testing';

// The actions on a message and in the composer (CHAT-7) and translating a
// message (V2-13: the mock marks each text with the language instead of
// translating it), on the mocks, signed in as Ada.

const feed = () => screen.findByRole('feed', { name: 'Messages' });

async function articleWith(text: string | RegExp) {
  const item = (await within(await feed()).findByText(text)).closest('article');
  if (!item) throw new Error(`no message ${String(text)}`);
  return item;
}

const person = (i: number) => {
  const p = mockAccounts()[i];
  if (!p) throw new Error('no mock account');
  return p;
};

test('a quote-reply quotes the words, names their author and links the original', async () => {
  // Carla's message mentions Bob; the quote names him without a chip.
  addMessage(general, person(2).id, `Ask <@${person(1).id}> about it`);
  renderChat(`/channels/${general}`);
  await chooseMessageAction(await articleWith(/^Ask/), 'Reply with quote');
  const composer = screen.getByRole('textbox', { name: 'Message #general' });
  expect(composer).toHaveFocus();
  expect(screen.getByRole('group', { name: /^Quoting .*Carla/ })).toBeInTheDocument();
  await userEvent.type(composer, 'Will do{Enter}');

  const reply = await articleWith('Will do');
  expect(within(reply).getByText(/Carla.* wrote on/)).toBeInTheDocument();
  expect(within(reply).getByRole('link', { name: 'Open original' })).toHaveAttribute(
    'href',
    expect.stringMatching(/^\/messages\//),
  );
  const quote = reply.querySelector('blockquote');
  expect(quote).toHaveTextContent('Ask @Bob about it');
  expect(quote?.querySelector('[data-mention]')).toBeNull();
  expect(quote?.querySelector('[data-named]')).toHaveTextContent('@Bob');
  expect(screen.queryByRole('group', { name: /^Quoting .*Carla/ })).not.toBeInTheDocument();
});

test('a quote whose original retention removed keeps its author and time, without a link', async () => {
  addMessage(general, person(1).id, '> old words\n\nStill true', {
    quote: { authorId: person(2).id, createdAt: '2026-01-05T09:00:00Z' },
  });
  renderChat(`/channels/${general}`);
  const item = await articleWith('Still true');
  expect(await within(item).findByText(/Carla.* wrote on/)).toBeInTheDocument();
  expect(within(item).queryByRole('link', { name: 'Open original' })).not.toBeInTheDocument();
});

test('a message is forwarded to another conversation as a quote', async () => {
  renderChat(`/channels/${general}`);
  await chooseMessageAction(
    await articleWith('Thanks, Carla. I put it in the calendar.'),
    'Forward…',
  );
  const dialog = await screen.findByRole('dialog', { name: 'Forward message' });
  // Outside the actions bar, which a phone hides once the focus leaves it:
  // a modal dialog in it would leave the page inert and unseen.
  expect(dialog.closest('.msg-actions')).toBeNull();
  await userEvent.click(within(dialog).getByRole('combobox', { name: 'To conversations' }));
  await userEvent.click(await within(dialog).findByRole('option', { name: /engineering/ }));
  await userEvent.type(within(dialog).getByRole('textbox', { name: /Add a message/ }), 'FYI');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Forward' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Forward message' })).not.toBeInTheDocument();
  });
  const forwarded = state.messages.at(-1);
  expect(forwarded?.channelId).toBe(engineering);
  expect(forwarded?.markdown).toBe('> Thanks, Carla. I put it in the calendar.\n\nFYI');
  expect(forwarded?.quote?.authorId).toBe(person(0).id);
});

test('copy link puts the permalink on the clipboard', async () => {
  const writeText = vi.fn(() => Promise.resolve());
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  renderChat(`/channels/${general}`);
  await chooseMessageAction(await articleWith(/Welcome to/), 'Copy link');
  const id = state.messages.find((m) => m.markdown.startsWith('Welcome'))?.id ?? '';
  expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/messages/${id}`);
});

test('marking unread from a message moves the read position before it', async () => {
  renderChat(`/channels/${general}`);
  await chooseMessageAction(await articleWith(/Welcome to/), 'Mark unread from here');
  await waitFor(() => {
    expect(state.reads.get(general)).toBe('');
  });
});

test('marking a reply unread moves the thread read position before it', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const replies = await screen.findByRole('feed', { name: 'Replies' });
  // The replies load after the feed shows; wait for the first one.
  const reply = await within(replies).findByText('Integration tests pass on main.');
  const first = reply.closest('article');
  if (!first) throw new Error('no reply');
  await chooseMessageAction(first, 'Mark unread from here');
  await waitFor(() => {
    expect(extraState.threadReads.get(releaseThread)).toBe('');
  });
});

test('a permalink opens the channel at the message, or says it is not there', async () => {
  const pages = [...chatPages, { path: '/messages/$messageId', component: MessageRoute }];
  const id = state.messages.find((m) => m.markdown.startsWith('Welcome'))?.id ?? '';
  const router = renderChat(`/messages/${id}`, pages);
  await waitFor(() => {
    expect(router.state.location.pathname).toBe(`/channels/${general}`);
  });
  expect(router.state.location.search).toEqual({ message: id });

  await act(() => router.navigate({ to: '/messages/$messageId', params: { messageId: 'nope' } }));
  expect(await screen.findByText('This message is not available')).toBeInTheDocument();
});

test('the up arrow in an empty composer edits the newest own message', async () => {
  renderChat(`/channels/${general}`);
  const composer = await screen.findByRole('textbox', { name: 'Message #general' });
  await userEvent.type(composer, 'Mine{Enter}');
  await articleWith('Mine');
  const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView');
  // The feed's scrolls, and whether each came once the edit form was in:
  // its request, not the feed's jump to the message before it.
  const feedScrolls: boolean[] = [];
  const scrolledTo = vi.spyOn(Element.prototype, 'scrollTo').mockImplementation(function (
    this: Element,
  ) {
    if (this.classList.contains('msg-frame'))
      feedScrolls.push(this.querySelector('.msg-edit') !== null);
  });
  await userEvent.type(composer, '{ArrowUp}');
  const edit = await screen.findByRole('textbox', { name: 'Edit message' });
  expect(edit).toHaveTextContent('Mine');
  // The editor has the focus, the caret at the end, and the form has the
  // feed's virtualizer bring the message into view (EditInView); it scrolls
  // nothing itself, which the virtualizer would undo.
  await waitFor(() => {
    expect(edit).toHaveFocus();
  });
  const caret = window.getSelection();
  expect(caret?.anchorNode?.textContent).toBe('Mine');
  expect(caret?.anchorOffset).toBe('Mine'.length);
  await waitFor(() => {
    expect(feedScrolls).toContain(true);
  });
  expect(scrolled.mock.contexts.some((el) => (el as Element).closest('.msg-frame'))).toBe(false);
  scrolled.mockRestore();
  scrolledTo.mockRestore();
});

test('the up arrow passes over a system line of the person to their newest message', async () => {
  addMessage(general, me(), 'Before the topic');
  addSystem(general, me(), { kind: 'topic', to: 'Lunch' });
  renderChat(`/channels/${general}`);
  const composer = await screen.findByRole('textbox', { name: 'Message #general' });
  await articleWith('Before the topic');
  await userEvent.type(composer, '{ArrowUp}');
  expect(await screen.findByRole('textbox', { name: 'Edit message' })).toHaveTextContent(
    'Before the topic',
  );
});

test("editing a quote changes only one's own comment", async () => {
  const quote = addMessage(general, me(), '> Lunch at noon?\n\nI am in', {
    quote: { messageId: 'original', authorId: person(1).id, createdAt: new Date().toISOString() },
  });
  renderChat(`/channels/${general}`);
  const composer = await screen.findByRole('textbox', { name: 'Message #general' });
  await articleWith('I am in');
  await userEvent.type(composer, '{ArrowUp}');
  const edit = await screen.findByRole('textbox', { name: 'Edit your comment' });
  expect(edit).toHaveTextContent(/^I am in$/);
  expect(screen.getByText('The quoted words stay as they were written.')).toBeInTheDocument();
  await userEvent.type(edit, ' too{Enter}');
  await waitFor(() => {
    expect(quote.markdown).toBe('> Lunch at noon?\n\nI am in too');
  });
});

test('a fenced block in a known language is highlighted', async () => {
  addMessage(general, person(1).id, '```go\nfunc main() { return "x" }\n```');
  renderChat(`/channels/${general}`);
  // Highlighted, the block is drawn anew: it is looked up each time.
  const block = () => screen.getByRole('region', { name: 'Code in go' });
  await waitFor(() => {
    expect(block().querySelector('.hljs-keyword')).toHaveTextContent('func');
  });
  expect(block().querySelector('.hljs-string')).toHaveTextContent('"x"');
});

/** The chat with Ada's realtime topics, which tell of each step of an answer. */
function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

test('a German message shows in English beside the original, marked as machine translated', async () => {
  addMessage(general, person(2).id, 'Das Release ist am Freitag.');
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  const item = await articleWith('Das Release ist am Freitag.');
  const menu = await openMessageMenu(item);
  await userEvent.click(within(menu).getByRole('menuitem', { name: 'Translate' }));
  expect(await within(item).findByText(/^Machine translated by /)).toBeInTheDocument();
  expect(await within(item).findByText('[en] Das Release ist am Freitag.')).toBeInTheDocument();
  expect(within(item).getByText('Das Release ist am Freitag.')).toBeInTheDocument();
  await waitFor(() => {
    expect(screen.getByText(/The translation by .* is ready\./)).toBeInTheDocument();
  });
  await userEvent.click(within(item).getByRole('button', { name: 'Hide translation' }));
  expect(within(item).queryByText(/^Machine translated by /)).not.toBeInTheDocument();
});

test('an encrypted channel shows no plaintext the server lists, and offers no translation', async () => {
  const channel = state.channels.find((c) => c.id === general);
  if (!channel) throw new Error('no #general');
  channel.encrypted = true;
  addMessage(general, person(2).id, 'Geheim');
  renderChat(`/channels/${general}`);
  // Every message the server lists without ciphertext shows as not
  // encrypted; the newest is the one just added.
  const notices = await within(await feed()).findAllByText(/^Not encrypted: this message can’t/);
  const item = notices.at(-1)?.closest('article');
  if (!item) throw new Error('no message');
  expect(within(item).queryByText('Geheim')).not.toBeInTheDocument();
  const menu = await openMessageMenu(item);
  expect(within(menu).getByRole('menuitem', { name: 'Copy link' })).toBeInTheDocument();
  expect(within(menu).queryByRole('menuitem', { name: 'Translate' })).not.toBeInTheDocument();
});

test('without an assistant the message is not translated, and nothing says it is', async () => {
  addMessage(general, person(2).id, 'Kein Assistent');
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  // renderChat resets the mocks; then Ada loses every assistant that would translate.
  for (let a = mockCommandAssistant(me()); a; a = mockCommandAssistant(me())) a.disabled = true;
  const item = await articleWith('Kein Assistent');
  await chooseMessageAction(item, 'Translate');
  expect(await within(item).findByText('Not translated')).toBeInTheDocument();
  expect(within(item).queryByText(/^Machine translated by /)).not.toBeInTheDocument();
  const problem = /^No assistant translates for you\./;
  // Shown in the notice, and announced instead of "ready".
  expect(within(item).getAllByText(problem)).toHaveLength(2);
  expect(within(item).getByRole('status')).toHaveTextContent(problem);
  expect(screen.queryByText(/is ready\./)).not.toBeInTheDocument();
});

test('a new translation of a message stops the one it replaces', async () => {
  addMessage(general, person(2).id, 'Noch einmal');
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  const item = await articleWith('Noch einmal');
  const before = keptCommandAnswers();
  await chooseMessageAction(item, 'Translate');
  await waitFor(() => {
    expect(keptCommandAnswers()).toHaveLength(before.length + 1);
  });
  const first = keptCommandAnswers().find((id) => !before.includes(id));
  await chooseMessageAction(item, 'Translate');
  await waitFor(() => {
    expect(keptCommandAnswers()).not.toContain(first);
  });
  expect(keptCommandAnswers()).toHaveLength(before.length + 1);
});
