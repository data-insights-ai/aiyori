// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { me, state } from '../../chat/mocks/chatState';
import {
  chatPages,
  engineering,
  fieldText,
  general,
  openAdd,
  releaseThread,
  renderChat,
} from '../../chat/testing';
import { SignedInTopics } from '../../../realtime/useTopic';
import { composerActions, preloadSlots } from '../../slots';
import { setMockAnswerPace } from '../mocks/answers';
import { draftHelpAction } from './composerAction';
import { keptCommandAnswers } from '../mocks/commandAnswers';
import { mockConnectGoogle } from '../../connectors/mocks/connectors';

// Draft help in the composer, on the mocks (src/features/assistant/mocks/
// draftRevisions.ts: the mock's assistant capitalizes and fixes "teh",
// marks a translation with its language), signed in as Ada, an admin
// with an assistant of her own.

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

const button = async (scope?: HTMLElement) =>
  (await openAdd(scope)).getByRole('button', { name: 'Revise with assistant…' });

async function openMenu() {
  await userEvent.click(await button());
  return screen.findByRole('menu');
}

test('a preset replaces the draft with the revision, and Undo brings the draft back', async () => {
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  const composer = await screen.findByRole('textbox', { name: 'Message #general' });
  await userEvent.type(composer, 'i do teh release');
  const menu = await openMenu();
  expect(
    within(menu)
      .getAllByRole('menuitem')
      .map((i) => i.textContent),
  ).toEqual([
    'Improve',
    'Fix spelling and grammar',
    'Make it shorter',
    'More formal',
    'More friendly',
    'Format nicely as Markdown',
    'English',
    'German',
    'Spanish',
    'Your own instruction…',
  ]);
  // Her own assistant first, which revises unless she chooses the organization's.
  expect(
    within(menu)
      .getAllByRole('menuitemradio')
      .map((i) => [i.textContent, i.getAttribute('aria-checked')]),
  ).toEqual([
    ['Research Aid', 'true'],
    ['Release Helper', 'false'],
  ]);
  await userEvent.click(within(menu).getByRole('menuitem', { name: 'Improve' }));
  await waitFor(() => {
    expect(fieldText(composer)).toBe('I do the release');
  });
  expect(await screen.findByText(/revised your draft/)).toBeInTheDocument();
  await waitFor(() => {
    expect(keptCommandAnswers()).toEqual([]);
  });
  await userEvent.click(screen.getByRole('button', { name: 'Undo' }));
  expect(fieldText(composer)).toBe('i do teh release');
  expect(state.messages.some((m) => m.markdown.includes('teh'))).toBe(false);
});

test('in a thread the translation goes into the reply, and the editor undoes it in one step', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`, chatPages, WithTopics);
  const thread = within(await screen.findByRole('region', { name: 'Thread' }));
  const composer = await thread.findByRole('textbox');
  await userEvent.type(composer, 'see you');
  await userEvent.click(await button(await screen.findByRole('region', { name: 'Thread' })));
  const menu = await screen.findByRole('menu', { hidden: true });
  await userEvent.click(within(menu).getByRole('menuitem', { name: 'German', hidden: true }));
  await waitFor(() => {
    expect(fieldText(composer)).toBe('[de] see you');
  });
  await userEvent.click(composer);
  await userEvent.keyboard('{Control>}z{/Control}');
  expect(fieldText(composer)).toBe('see you');
});

test('an own instruction is asked for in a dialog', async () => {
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  const composer = await screen.findByRole('textbox', { name: 'Message #general' });
  await userEvent.type(composer, 'no');
  const menu = await openMenu();
  await userEvent.click(within(menu).getByRole('menuitem', { name: 'Your own instruction…' }));
  const dialog = await screen.findByRole('dialog', { name: 'Revise the draft' });
  await userEvent.type(
    within(dialog).getByRole('textbox', { name: /What should your assistant do/ }),
    'say it kindly',
  );
  await userEvent.click(within(dialog).getByRole('button', { name: 'Revise' }));
  await waitFor(() => {
    expect(fieldText(composer)).toBe('no (say it kindly)');
  });
});

test('an empty draft says why nothing is revised', async () => {
  renderChat(`/channels/${engineering}`, chatPages, WithTopics);
  const icon = await button();
  await userEvent.click(icon);
  expect(await screen.findByText('Write a draft first.', { selector: 'p' })).toHaveAttribute(
    'role',
    'status',
  );
  expect(screen.queryByRole('menu')).not.toBeInTheDocument();
});

test('an encrypted conversation’s composer runs no draft help', async () => {
  await preloadSlots();
  const sealed = composerActions(true);
  expect(sealed).not.toContain(draftHelpAction);
  expect(composerActions()).toContain(draftHelpAction);
});

test('with a calendar connected, an empty draft asks the calendar and gets the answer in the field', async () => {
  mockConnectGoogle(['calendar']);
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  const composer = await screen.findByRole('textbox', { name: 'Message #general' });
  const menu = await openMenu();
  expect(
    within(menu)
      .getAllByRole('menuitem', { hidden: true })
      .map((i) => i.textContent),
  ).toEqual(['Ask your calendar…']);
  await userEvent.click(
    within(menu).getByRole('menuitem', { name: 'Ask your calendar…', hidden: true }),
  );
  const dialog = await screen.findByRole('dialog', { name: 'Ask your calendar' });
  await userEvent.type(
    within(dialog).getByRole('textbox', { name: /Your question/ }),
    'Do I have time Tuesday afternoon?',
  );
  await userEvent.click(within(dialog).getByRole('button', { name: 'Ask' }));
  await waitFor(() => {
    expect(fieldText(composer)).toBe('I am free from 11:00 to 14:00 and after 15:00.');
  });
});
