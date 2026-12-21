// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { Outlet } from '@tanstack/react-router';

import { openRecord } from '../../test/dialogs';
import { setMockAnswerPace } from '../assistant/mocks/answers';
import { me } from '../chat/mocks/chatState';
import { SignedInTopics } from '../../realtime/useTopic';
import { current as workflowsMock } from '../workflows/mocks/workflowState';
import { integrations, mockDelivery } from './mocks/integrationState';
import {
  channelDetailsPage,
  chatPages,
  engineering,
  fieldText,
  general,
  releaseThread,
  renderChat,
} from '../chat/testing';

import { SlashCommandsAdminPage } from './admin/IntegrationsAdminPage';
import { scrollToEnds } from '../../test/intersection';

// The integrations on the mocks (src/features/integrations/mocks/integrationState.ts), signed in
// as Ada, an admin: #engineering has the incoming webhook "Deploy bot" and
// the outgoing "CI"; /deploy and /weather are registered, and her own
// "Research Aid" answers her personal commands.

/** Renders the chat with the integrations pages at path. */
/** The pages at path; with the signed-in person's realtime topics when
 * a test needs their events. */
function renderAt(path: string, topics = false) {
  renderChat(
    path,
    [
      ...chatPages,
      channelDetailsPage,
      { path: '/admin/commands', component: SlashCommandsAdminPage },
    ],
    topics ? WithTopics : undefined,
  );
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
const webhooksAt = `/channels/${engineering}/details/integrations`;
/** Opens the dialog that creates a webhook. */
const newWebhook = async () => {
  await userEvent.click(await screen.findByRole('button', { name: 'New webhook' }));
  return within(await screen.findByRole('dialog', { name: 'New webhook' }));
};
/** Opens the dialog that registers a slash command. */
const newCommand = async () => {
  await userEvent.click(await screen.findByRole('button', { name: 'Register a slash command' }));
  return within(await screen.findByRole('dialog', { name: 'Register a slash command' }));
};
const ci = () => integrations.webhooks.find((w) => w.name === 'CI')?.id ?? '';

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

test('an unknown /word is posted as written; a command runs in a thread', async () => {
  renderAt(`/channels/${engineering}?thread=${releaseThread}`);
  const text = await composer();
  await userEvent.type(text, '/nope not a command{Enter}');
  expect(await within(await messages()).findByText('/nope not a command')).toBeInTheDocument();
  const thread = screen.getByRole('region', { name: 'Thread' });
  await userEvent.type(within(thread).getByLabelText('Message the thread'), '/me waves{Enter}');
  const replies = within(thread).getByRole('feed', { name: 'Replies' });
  expect((await within(replies).findByText('waves')).tagName).toBe('EM');
});

test('a webhook message shows its account with the App badge', async () => {
  renderAt(`/channels/${engineering}`);
  const list = await messages();
  const item = await within(list).findByRole('article', { name: /^Deploy bot at/ });
  expect(within(item).getByText('Workflow')).toBeInTheDocument();
  expect(within(item).getByText('Deployed').tagName).toBe('STRONG');
  expect(within(list).getAllByText('Workflow')).toHaveLength(1);
});

test('an incoming webhook is created and its URL shown once', async () => {
  renderAt(webhooksAt);
  expect(await screen.findByRole('heading', { name: 'Deploy bot' })).toBeInTheDocument();
  const form = await newWebhook();
  await userEvent.click(form.getByRole('button', { name: 'Next' }));
  await userEvent.type(form.getByLabelText('Name'), 'Alerts');
  await userEvent.click(form.getByRole('button', { name: 'Create webhook' }));
  expect(await screen.findByText('Copy the URL of Alerts now')).toBeInTheDocument();
  expect(document.body).toHaveTextContent(/\/api\/v1\/hooks\/\S+\?token=\S+/);
  await userEvent.click(screen.getByRole('button', { name: 'Done' }));
  expect(await screen.findByRole('heading', { name: 'Alerts' })).toBeInTheDocument();
  expect(document.body).not.toHaveTextContent(/\?token=/);
  // The focus returns to what opened the dialog.
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'New webhook' })).toHaveFocus();
  });
});

test("an incoming webhook's action URL gets the answers, signed with a secret shown once", async () => {
  renderAt(webhooksAt);
  const form = await newWebhook();
  await userEvent.click(form.getByRole('button', { name: 'Next' }));
  await userEvent.type(form.getByLabelText('Name'), 'Approvals');
  await userEvent.type(
    form.getByLabelText('Action URL (optional)'),
    'https://approvals.example.org/in',
  );
  expect(form.queryByLabelText('Trigger words')).not.toBeInTheDocument();
  await userEvent.click(form.getByRole('button', { name: 'Create webhook' }));
  expect(await screen.findByText('How to check a request')).toBeInTheDocument();
  expect(screen.getByText('Copy the URL of Approvals now')).toBeInTheDocument();
  expect(screen.getByText('Copy the secret of Approvals now')).toBeInTheDocument();
  const hook = () => integrations.webhooks.find((w) => w.name === 'Approvals');
  expect(hook()?.url).toBe('https://approvals.example.org/in');
  await userEvent.click(screen.getByRole('button', { name: 'Done' }));

  const record = await openRecord('Approvals');
  await userEvent.click(record.getByRole('button', { name: 'Edit' }));
  await userEvent.clear(record.getByLabelText('Action URL (optional)'));
  await userEvent.click(record.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(hook()?.url).toBeUndefined();
  });
});

test('an outgoing webhook shows its signing secret and how to verify', async () => {
  renderAt(webhooksAt);
  const form = await newWebhook();
  await userEvent.click(form.getByRole('radio', { name: /^Outgoing/ }));
  await userEvent.click(form.getByRole('button', { name: 'Next' }));
  await userEvent.type(form.getByLabelText('Name'), 'Archive');
  await userEvent.type(form.getByLabelText('URL'), 'https://archive.example.org/in');
  await userEvent.type(form.getByLabelText('Trigger words'), '!archive, !keep');
  await userEvent.click(form.getByRole('button', { name: 'Create webhook' }));
  expect(await screen.findByText('How to check a request')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Done' }));
  const hook = await openRecord('Archive');
  expect(hook.getByText('!archive')).toBeInTheDocument();
  expect(integrations.webhooks.at(-1)?.triggerWords).toEqual(['!archive', '!keep']);
});

test('the delivery log shows state and errors, follows events and pages', async () => {
  for (let i = 0; i < 18; i++) mockDelivery(ci(), 'delivered');
  renderAt(webhooksAt);
  const hook = await openRecord('CI');
  await userEvent.click(hook.getByRole('button', { name: 'Deliveries of CI' }));
  const log = await hook.findByRole('list', { name: 'Deliveries of CI' });
  await waitFor(() => {
    expect(within(log).getAllByRole('listitem')).toHaveLength(20);
  });
  mockDelivery(ci(), 'failed');
  await waitFor(() => {
    expect(within(log).getAllByText('failed')).toHaveLength(1);
  });
  scrollToEnds();
  await waitFor(() => {
    expect(within(log).getAllByRole('listitem')).toHaveLength(22);
  });
  expect(log).toHaveTextContent('status 500');
  expect(log).toHaveTextContent('pending');
});

test('an outgoing webhook is edited in place', async () => {
  renderAt(webhooksAt);
  const hook = await openRecord('CI');
  await userEvent.click(hook.getByRole('button', { name: 'Edit' }));
  await userEvent.clear(hook.getByLabelText('Trigger words'));
  await userEvent.type(hook.getByLabelText('Trigger words'), '!ci');
  await userEvent.click(hook.getByRole('button', { name: 'Save' }));
  expect(await hook.findByText('!ci')).toBeInTheDocument();
  expect(integrations.webhooks.find((w) => w.name === 'CI')?.triggerWords).toEqual(['!ci']);
});

test('rotating and deleting ask first', async () => {
  renderAt(webhooksAt);
  let hook = await openRecord('Deploy bot');
  await userEvent.click(hook.getByRole('button', { name: 'Replace secret of Deploy bot' }));
  const ask = await screen.findByRole('dialog', { name: 'Replace the secret of Deploy bot?' });
  await userEvent.click(within(ask).getByRole('button', { name: 'Replace secret' }));
  expect(await screen.findByText('Copy the URL of Deploy bot now')).toBeInTheDocument();
  await userEvent.click(hook.getByRole('button', { name: 'Close' }));
  hook = await openRecord('CI');
  await userEvent.click(hook.getByRole('button', { name: 'Delete CI' }));
  const confirm = await screen.findByRole('dialog', { name: 'Delete CI?' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
  await waitFor(() => {
    expect(screen.queryByRole('heading', { name: 'CI' })).not.toBeInTheDocument();
  });
  // The deleted row took the focus with it; it moves to the collection's create action.
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'New webhook' })).toHaveFocus();
  });
});

test('an admin registers a slash command; a taken name is explained', async () => {
  renderAt('/admin/commands');
  expect(await screen.findByRole('heading', { name: '/deploy' })).toBeInTheDocument();
  let form = await newCommand();
  await userEvent.type(form.getByLabelText('Name'), 'status');
  await userEvent.type(form.getByLabelText('Description'), 'Shows the service status');
  await userEvent.type(form.getByLabelText('URL'), 'https://status.example.org/cmd');
  await userEvent.click(form.getByRole('radio', { name: /^Only the caller/ }));
  await userEvent.click(form.getByRole('button', { name: 'Register command' }));
  expect(await screen.findByText('Copy the secret of /status now')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Done' }));
  expect(await screen.findByRole('heading', { name: '/status' })).toBeInTheDocument();
  expect(integrations.commands.find((c) => c.name === 'status')?.visibility).toBe('private');

  form = await newCommand();
  await userEvent.type(form.getByLabelText('Name'), 'deploy');
  await userEvent.type(form.getByLabelText('Description'), 'Again');
  await userEvent.type(form.getByLabelText('URL'), 'https://example.org');
  await userEvent.click(form.getByRole('button', { name: 'Register command' }));
  expect(await form.findByRole('alert')).toHaveTextContent('exists already');
});

test('a command is edited, its calls are listed and it is removed', async () => {
  renderAt('/admin/commands');
  let command = await openRecord('/deploy');
  await userEvent.click(command.getByRole('button', { name: 'Calls of /deploy' }));
  const calls = await command.findByRole('list', { name: 'Calls of /deploy' });
  expect(within(calls).getByText('delivered')).toBeInTheDocument();
  await userEvent.click(command.getByRole('button', { name: 'Close' }));
  command = await openRecord('/weather');
  await userEvent.click(command.getByRole('button', { name: 'Edit' }));
  await userEvent.clear(command.getByLabelText('Description'));
  await userEvent.type(command.getByLabelText('Description'), 'Weather for a city');
  await userEvent.click(command.getByRole('button', { name: 'Save' }));
  expect(await command.findByText('Weather for a city', { selector: 'dd' })).toBeInTheDocument();
  expect(integrations.commands.find((c) => c.name === 'weather')?.description).toBe(
    'Weather for a city',
  );
  await userEvent.click(command.getByRole('button', { name: 'Delete /weather' }));
  const confirm = await screen.findByRole('dialog', { name: 'Delete /weather?' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
  await waitFor(() => {
    expect(screen.queryByRole('heading', { name: '/weather' })).not.toBeInTheDocument();
  });
});

test('outgoing webhooks and commands show as triggers on their agent', async () => {
  renderAt(webhooksAt);
  const row = async (name: string) =>
    (await screen.findByRole('heading', { name })).closest('.di-record') ?? document.body;
  expect(await row('CI')).toHaveTextContent('Trigger on the agent CI');
  expect(await row('Deploy bot')).not.toHaveTextContent('Trigger on');
  const hook = await openRecord('CI');
  // A channel's owner reads it too: it names no page only admins open.
  expect(
    hook.getByText(
      "CI, which has no runtime of its own. Admins see each of its calls in the agents' log.",
    ),
  ).toBeInTheDocument();
});

test('a slash command shows as a trigger on its agent', async () => {
  renderAt('/admin/commands');
  const row = (await screen.findByRole('heading', { name: '/deploy' })).closest('.di-record');
  expect(row).toHaveTextContent('Trigger on the agent Deploy');
  const command = await openRecord('/deploy');
  expect(
    command.getByText(
      "Deploy, which has no runtime of its own. Admins see each of its calls in the agents' log.",
    ),
  ).toBeInTheDocument();
});

test('a webhook an admin set up is marked; an outgoing URL must be https', async () => {
  renderAt(webhooksAt);
  const row = async (name: string) =>
    (await screen.findByRole('heading', { name })).closest('.di-record') ?? document.body;
  expect(await row('Deploy bot')).toHaveTextContent('Set up by an admin');
  expect(await row('CI')).not.toHaveTextContent('Set up by an admin');
  const form = await newWebhook();
  await userEvent.click(form.getByRole('radio', { name: /^Outgoing/ }));
  await userEvent.click(form.getByRole('button', { name: 'Next' }));
  await userEvent.type(form.getByLabelText('Name'), 'Plain');
  await userEvent.type(form.getByLabelText('URL'), 'http://archive.example.org/in');
  expect(form.getByText(/An https address/)).toBeInTheDocument();
  await userEvent.click(form.getByRole('button', { name: 'Create webhook' }));
  expect(await form.findByRole('alert')).toHaveTextContent('The URL must be https');
  // An admin's webhook may call a listed internal host, over http too.
  await userEvent.clear(form.getByLabelText('URL'));
  await userEvent.type(form.getByLabelText('URL'), 'http://deploy.internal.example.org:8443/x');
  await userEvent.click(form.getByRole('button', { name: 'Create webhook' }));
  expect(await screen.findByText('How to check a request')).toBeInTheDocument();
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
