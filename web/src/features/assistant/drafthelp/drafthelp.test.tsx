// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { onlineManager } from '@tanstack/react-query';
import { Outlet } from '@tanstack/react-router';
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { me, state } from '../../chat/mocks/chatState';
import {
  chatPages,
  chooseMessageAction,
  engineering,
  fieldText,
  general,
  offersMessageAction,
  openAdd,
  releaseThread,
  renderChat,
  send,
} from '../../chat/testing';
import { SignedInTopics } from '../../../realtime/useTopic';
import { composerActions, preloadSlots } from '../../slots';
import { setMockAnswerPace } from '../mocks/answers';
import { draftHelpAction } from './composerAction';
import { keptCommandAnswers } from '../mocks/commandAnswers';
import { mockConnectGoogle } from '../../connectors/mocks/connectors';

// Writing with one's agent, on the mocks (src/features/assistant/mocks/
// draftRevisions.ts: the mock's assistant capitalizes and fixes "teh",
// marks a translation with its language and an instruction in brackets),
// signed in as Ada, an admin with an assistant of her own.

beforeEach(() => {
  setMockAnswerPace(0, 2);
});

function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

const box = () => screen.findByRole('textbox', { name: 'Message #general' });
const press = async (name: string) => {
  await userEvent.click(await screen.findByRole('button', { name }));
};
const words = () => screen.findByRole('textbox', { name: /^What should Research Aid/ });
const suggested = () => screen.findByRole('group', { name: 'Suggestion' });

/** #general with a text written and the help open. */
async function helpWith(text: string) {
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  const field = await box();
  if (text !== '') await userEvent.type(field, text);
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Write with agent…' }));
  await waitFor(async () => {
    expect(await words()).toHaveFocus();
  });
  return field;
}

test('a suggestion shows beside the text, which changes only once it is used, and Undo brings it back', async () => {
  const field = await helpWith('i do teh release');
  await press('Improve');
  await waitFor(async () => {
    expect(await suggested()).toHaveTextContent('I do the release');
  });
  expect(await screen.findByRole('button', { name: 'Use it' })).toBeVisible();
  expect(fieldText(field)).toBe('i do teh release');
  await waitFor(() => {
    expect(keptCommandAnswers()).toEqual([]);
  });
  await press('Use it');
  expect(fieldText(field)).toBe('I do the release');
  expect(screen.getByText('The suggestion of Research Aid is in your message.')).toBeVisible();
  // Undo brings the own text back, also once one typed on.
  await userEvent.type(field, ' now');
  await press('Undo');
  expect(fieldText(field)).toBe('i do teh release');
  expect(state.messages.some((m) => m.markdown.includes('teh'))).toBe(false);
});

test('Enter asks in own words and sends nothing, and the next request works on the suggestion', async () => {
  const before = state.messages.length;
  const field = await helpWith('no');
  await userEvent.keyboard('say it kindly{Enter}');
  await screen.findByRole('button', { name: 'Use it' });
  expect(await suggested()).toHaveTextContent('no (say it kindly)');
  await userEvent.type(await words(), 'shorter{Enter}');
  await waitFor(async () => {
    expect(await suggested()).toHaveTextContent('no (say it kindly) (shorter)');
  });
  await screen.findByRole('button', { name: 'Use it' });
  expect(state.messages).toHaveLength(before);
  await press('Discard');
  expect(screen.queryByRole('group', { name: 'Suggestion' })).not.toBeInTheDocument();
  await userEvent.click(await words());
  await userEvent.keyboard('{Escape}');
  expect(screen.queryByRole('textbox', { name: /^What should/ })).not.toBeInTheDocument();
  expect(field).toHaveFocus();
  expect(fieldText(field)).toBe('no');
});

test('without a text the agent suggests a reply, or writes what one asks for', async () => {
  const field = await helpWith('');
  expect(screen.queryByRole('button', { name: 'Improve' })).not.toBeInTheDocument();
  await press('Suggest a reply');
  await press('Use it');
  expect(fieldText(field)).toBe('I can take that over.');
});

test('closing the help while it writes leaves the text and keeps no answer', async () => {
  setMockAnswerPace(10_000, 10_000);
  const field = await helpWith('hello');
  await press('Improve');
  await waitFor(() => {
    expect(keptCommandAnswers()).toHaveLength(1);
  });
  await screen.findByText('Research Aid is writing a suggestion.');
  await press('Close the writing help');
  await waitFor(() => {
    expect(keptCommandAnswers()).toEqual([]);
  });
  expect(fieldText(field)).toBe('hello');
});

test('a request that waited offline sends nothing once the help is closed', async () => {
  const field = await helpWith('hello');
  const asked = vi.spyOn(api, 'POST');
  onlineManager.setOnline(false);
  try {
    await press('Improve');
    await press('Close the writing help');
  } finally {
    onlineManager.setOnline(true);
  }
  // What is asked later is answered, so the one before had its turn.
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Write with agent…' }));
  await press('Make it shorter');
  await screen.findByRole('button', { name: 'Use it' });
  expect(asked).toHaveBeenCalledTimes(1);
  expect(asked).toHaveBeenCalledWith(
    '/channels/{channelId}/draft-revisions',
    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment -- vitest's matcher
    expect.objectContaining({ body: expect.objectContaining({ preset: 'shorter' }) }),
  );
  expect(fieldText(field)).toBe('hello');
  asked.mockRestore();
});

test('the focus stays in the help as its buttons come and go', async () => {
  await helpWith('i do teh release');
  await press('Improve');
  expect(screen.getByRole('button', { name: 'Improve' })).toHaveFocus();
  await screen.findByRole('button', { name: 'Use it' });
  expect(screen.getByRole('button', { name: 'Improve' })).toHaveFocus();
  await press('Discard');
  expect(screen.getByRole('region', { name: 'Write with Research Aid' })).toHaveFocus();
});

test('in a thread a translation by the chosen agent goes into the reply', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`, chatPages, WithTopics);
  const pane = await screen.findByRole('region', { name: 'Thread' });
  const thread = within(pane);
  const field = await thread.findByRole('textbox');
  await userEvent.type(field, 'see you');
  await userEvent.click((await openAdd(pane)).getByRole('button', { name: 'Write with agent…' }));
  await userEvent.click(await thread.findByRole('button', { name: 'Write with Research Aid' }));
  await userEvent.click(await screen.findByRole('menuitemradio', { name: 'Release Helper' }));
  await userEvent.click(await thread.findByRole('button', { name: 'Translate to' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'German' }));
  await userEvent.click(await thread.findByRole('button', { name: 'Use it' }));
  expect(fieldText(field)).toBe('[de] see you');
  expect(
    thread.getByText('The suggestion of Release Helper is in your message.'),
  ).toBeInTheDocument();
});

test('one’s own message is edited with the agent and changes only once it is saved', async () => {
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  await send(await box(), 'i do teh release');
  const feed = within(await screen.findByRole('feed'));
  const article = (await feed.findByText('i do teh release')).closest<HTMLElement>('article');
  if (!article) throw new Error('no article');
  await chooseMessageAction(article, 'Edit with agent…');
  await waitFor(async () => {
    expect(await words()).toHaveFocus();
  });
  await press('Improve');
  await press('Use it');
  expect(fieldText(await screen.findByRole('textbox', { name: 'Edit message' }))).toBe(
    'I do the release',
  );
  expect(state.messages.some((m) => m.markdown === 'I do the release')).toBe(false);
  await press('Save');
  await waitFor(() => {
    expect(state.messages.some((m) => m.markdown === 'I do the release')).toBe(true);
  });
});

test('a message of someone else offers no edit with the agent', async () => {
  renderChat(`/channels/${engineering}`, chatPages, WithTopics);
  const feed = within(await screen.findByRole('feed'));
  const [article] = await feed.findAllByRole('article', { name: /^Bob/ });
  if (!article) throw new Error('no message of Bob');
  expect(await offersMessageAction(article, 'Edit with agent…')).toBe(false);
});

test('an encrypted conversation’s composer runs no help to write', async () => {
  await preloadSlots();
  const sealed = composerActions(true);
  expect(sealed).not.toContain(draftHelpAction);
  expect(composerActions()).toContain(draftHelpAction);
});

test('with a calendar connected, one lets the agent read it for the own words', async () => {
  mockConnectGoogle(['calendar']);
  const field = await helpWith('');
  await press('Use my calendar');
  await userEvent.type(await words(), 'Do I have time Tuesday afternoon?{Enter}');
  await press('Use it');
  expect(fieldText(field)).toBe('I am free from 11:00 to 14:00 and after 15:00.');
});
