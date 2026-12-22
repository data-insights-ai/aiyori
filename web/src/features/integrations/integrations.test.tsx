// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { Outlet } from '@tanstack/react-router';

import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { signal } from '../../test/requests';
import { setMockAnswerPace } from '../assistant/mocks/answers';
import { me } from '../chat/mocks/chatState';
import { SignedInTopics } from '../../realtime/useTopic';
import { current as workflowsMock } from '../workflows/mocks/workflowState';
import {
  chatPages,
  engineering,
  fieldText,
  general,
  releaseThread,
  renderChat,
} from '../chat/testing';

// The composer's commands on the mocks (src/features/integrations/mocks/commands.ts),
// signed in as Ada, an admin: /deploy and /weather are the commands 0.4.9
// registered, not copied yet, and her own "Research Aid" answers her
// personal commands.

/** The pages at path; with the signed-in person's realtime topics when
 * a test needs their events. */
function renderAt(path: string, topics = false) {
  return renderChat(path, chatPages, topics ? WithTopics : undefined);
}

function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

const composer = () => screen.findByLabelText('Message #engineering');
const messages = () => screen.findByRole('feed', { name: 'Messages' });
const menu = () => screen.findByRole('listbox', { name: 'Commands' });

test('the / menu lists the commands by prefix with hints and descriptions', async () => {
  renderAt(`/channels/${engineering}`);
  const text = await composer();
  await userEvent.type(text, '/');
  const list = await menu();
  expect(
    within(list)
      .getAllByRole('option')
      .map((o) => o.textContent),
  ).toEqual([
    '/shrug [message]Posts your message followed by ¯\\_(ツ)_/¯',
    '/me <action>Posts an action in italics',
    '/meet [title]Starts a video call and posts its link',
    '/poll Question | Option | OptionStarts a poll',
    '/remind me <what> at 15:30 | in 20 min | tomorrowSets a reminder for you',
    '/topic <text>Sets the channel topic',
    '/deploy <environment>Deploy the main branch to an environment',
    '/weather <city>The weather in a city, only for you',
    '/catchupCatch up on what you have not read here, privately',
    '/summarize <today|12h|7d>Summarize a period here, privately',
    "/decisionsPropose the decisions, open questions and action items here for the channel's record",
    '/ask <question>Ask about the last 30 days here and the rest of the workspace, privately',
  ]);
  await userEvent.type(text, 'w');
  expect(within(await menu()).getAllByRole('option')).toHaveLength(1);
  expect(
    within(text.closest('.mention-field') ?? document.body).getByRole('status'),
  ).toHaveTextContent('1 command');
  await userEvent.type(text, ' ');
  expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
});

test('arrows move through the menu, Tab completes and Escape closes', async () => {
  renderAt(`/channels/${engineering}`);
  const text = await composer();
  await userEvent.type(text, '/');
  const options = within(await menu()).getAllByRole('option');
  expect(text).toHaveAttribute('aria-activedescendant', options[0]?.id);
  await userEvent.keyboard('{ArrowDown}');
  expect(text).toHaveAttribute('aria-activedescendant', options[1]?.id);
  await userEvent.keyboard('{Tab}');
  await waitFor(() => {
    expect(fieldText(text)).toBe('/me ');
  });
  expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  await userEvent.clear(text);
  await userEvent.type(text, '/de');
  await menu();
  await userEvent.keyboard('{Escape}');
  expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  expect(fieldText(text)).toBe('/de');
});

test('Enter on the menu completes; a public command posts in the channel', async () => {
  renderAt(`/channels/${engineering}`);
  const text = await composer();
  await userEvent.type(text, '/shr');
  await menu();
  await userEvent.keyboard('{Enter}');
  await waitFor(() => {
    expect(fieldText(text)).toBe('/shrug ');
  });
  await userEvent.type(text, 'so it goes{Enter}');
  expect(await within(await messages()).findByText('so it goes ¯\\_(ツ)_/¯')).toBeInTheDocument();
  expect(fieldText(text)).toBe('');
  await userEvent.type(text, '/deploy production{Enter}');
  const list = await messages();
  expect(await within(list).findByText('production')).toBeInTheDocument();
  const answer = within(list).getAllByRole('article').at(-1) ?? list;
  expect(within(answer).getByText('Deploy')).toBeInTheDocument();
  expect(within(answer).getByText('Workflow')).toBeInTheDocument();
});

test('/poll posts a poll; too few options answer with the usage, other refusals with their reason', async () => {
  renderAt(`/channels/${engineering}`);
  const text = await composer();
  await userEvent.type(text, '/poll Lunch?{Enter}');
  expect(
    await screen.findByText(
      'Start a poll as /poll Question | Option | Option, with 2 to 20 options.',
    ),
  ).toBeInTheDocument();
  await userEvent.clear(text);
  await userEvent.type(text, '/poll Lunch? | Pizza | Pizza{Enter}');
  expect(await screen.findByText('Please check your entries.')).toBeInTheDocument();
  expect(screen.queryByText(/Start a poll as/)).not.toBeInTheDocument();
  await userEvent.clear(text);
  await userEvent.type(text, '/poll Lunch? | Pizza | Sushi{Enter}');
  const list = await messages();
  expect(await within(list).findByRole('group', { name: 'Lunch?' })).toBeInTheDocument();
  expect(fieldText(text)).toBe('');
});

test('the arguments of a command take a mention from the same field', async () => {
  renderAt(`/channels/${engineering}`);
  const text = await composer();
  await userEvent.type(text, '/m');
  await menu();
  await userEvent.keyboard('{Enter}');
  await userEvent.type(text, 'waves at @Car');
  const people = await screen.findByRole('listbox', { name: 'People to mention' });
  expect(screen.queryByRole('listbox', { name: 'Commands' })).not.toBeInTheDocument();
  await userEvent.click(within(people).getByRole('option', { name: /Carla Reyes/ }));
  expect(fieldText(text)).toBe('/me waves at @Carla Reyes ');
  await userEvent.keyboard('{Enter}');
  const sent = await within(await messages()).findByText(/waves at/);
  expect(sent.tagName).toBe('EM');
  expect(within(sent).getByText('@Carla Reyes')).toHaveClass('mention');
});

test('a private answer shows only near the composer until dismissed', async () => {
  renderAt(`/channels/${engineering}`);
  const text = await composer();
  await userEvent.type(text, '/weather Graz{Enter}');
  const note = (await screen.findByText('Only visible to you')).closest('[role="note"]');
  expect(note).toHaveTextContent('Graz: 12 °C, light rain');
  expect(within(await messages()).queryByText(/light rain/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
  expect(screen.queryByText('Only visible to you')).not.toBeInTheDocument();
});

// The answer streams in, refetched on each event of the caller's topic;
// the status line speaks once it is complete.
test("an assistant's command answers only the caller and names the assistant", async () => {
  setMockAnswerPace(0);
  renderAt(`/channels/${engineering}`, true);
  const text = await composer();
  await userEvent.type(text, '/ask When is the release?{Enter}');
  const note = (await screen.findByText('Research Aid, only visible to you')).closest(
    '[role="note"]',
  );
  await waitFor(() => {
    expect(note).toHaveTextContent('From what I can read here: the release is on Friday.');
  });
  expect(note).not.toHaveAttribute('aria-busy', 'true');
  expect(within(await messages()).queryByText(/release is on/)).not.toBeInTheDocument();
  await userEvent.type(text, '/summarize 31d{Enter}');
  expect(await screen.findByRole('alert')).toBeInTheDocument();
});

test('an unknown /word asks before it is posted; a command runs in a thread', async () => {
  renderAt(`/channels/${engineering}?thread=${releaseThread}`);
  const text = await composer();
  // A path is no command.
  await userEvent.type(text, '/etc/hosts is wrong{Enter}');
  expect(await within(await messages()).findByText('/etc/hosts is wrong')).toBeInTheDocument();
  await userEvent.type(text, '/nope not a command{Enter}');
  const question = await screen.findByRole('dialog', { name: 'There is no command /nope here' });
  await userEvent.click(within(question).getByRole('button', { name: 'Keep writing' }));
  expect(fieldText(text)).toBe('/nope not a command');
  expect(within(await messages()).queryByText('/nope not a command')).not.toBeInTheDocument();
  await userEvent.type(text, '{Enter}');
  await userEvent.click(await screen.findByRole('button', { name: 'Send as a message' }));
  expect(fieldText(text)).toBe('');
  expect(await within(await messages()).findByText('/nope not a command')).toBeInTheDocument();
  const thread = screen.getByRole('region', { name: 'Thread' });
  await userEvent.type(within(thread).getByLabelText('Message the thread'), '/me waves{Enter}');
  const replies = within(thread).getByRole('feed', { name: 'Replies' });
  expect((await within(replies).findByText('waves')).tagName).toBe('EM');
});

test('a command that ran after the person left does not wait in the composer', async () => {
  const held = signal();
  server.use(
    http.post('/channels/{channelId}/commands', async () => {
      await held.when;
      return undefined;
    }),
  );
  const router = renderAt(`/channels/${engineering}`);
  await userEvent.type(await composer(), '/me waves{Enter}');
  await router.navigate({ to: '/channels/$channelId', params: { channelId: general } });
  await screen.findByLabelText('Message #general');
  held.done();
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  expect(await within(await messages()).findByText('waves')).toBeInTheDocument();
  expect(fieldText(await composer())).toBe('');
});

test('a webhook message shows its account with the App badge', async () => {
  renderAt(`/channels/${engineering}`);
  const list = await messages();
  const item = await within(list).findByRole('article', { name: /^Deploy bot at/ });
  expect(within(item).getByText('Workflow')).toBeInTheDocument();
  expect(within(item).getByText('Deployed').tagName).toBe('STRONG');
  expect(within(list).getAllByText('Workflow')).toHaveLength(1);
});

test("a channel's command workflow is in the menu by its name, and typing it starts its run", async () => {
  renderAt(`/channels/${general}`);
  const text = await screen.findByLabelText('Message #general');
  await userEvent.type(text, '/he');
  expect(
    within(await menu())
      .getAllByRole('option')
      .map((o) => o.textContent),
  ).toEqual(['/help [text]Ask for help']);
  await userEvent.clear(text);
  await userEvent.type(text, '/help the build is red{Enter}');
  await waitFor(() => {
    expect(workflowsMock().runs.at(-1)).toMatchObject({
      trigger: 'command',
      channelId: general,
      data: { 'trigger.text': 'the build is red' },
    });
  });
  // The mock stores the run before it answers; the field clears on the answer.
  await waitFor(() => {
    expect(fieldText(text)).toBe('');
  });
});
