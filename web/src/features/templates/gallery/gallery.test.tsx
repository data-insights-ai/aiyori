// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { server } from '../../../mocks/server';
import { useTopic } from '../../../realtime/useTopic';
import { openRecord } from '../../../test/dialogs';
import { addChannel, me } from '../../chat/mocks/chatState';
import { general, renderPage } from '../../chat/testing';
import { TemplatesPage } from '../TemplatesPage';

// Settings → AI → Templates on the mocks, signed in as Ada, an admin: the
// shipped daily standup, its form beside the preview, and applying it.

function MyTopic() {
  useTopic(`user:${me()}`);
  return null;
}

async function openStandup() {
  renderPage(TemplatesPage, <MyTopic />);
  return openRecord('Daily standup');
}

async function chooseChannel(dialog: { getByRole: typeof screen.getByRole }, name: string) {
  const field = dialog.getByRole('combobox', { name: /Channel of the standup/ });
  await userEvent.type(field, `#${name}`);
  await userEvent.click(await screen.findByRole('option', { name: `#${name}` }));
}

test('a template opens with its form beside the preview, which shows every part once the values are complete', async () => {
  const dialog = await openStandup();
  // The text starts with the template's example; the channel is chosen.
  expect(dialog.getByRole('textbox', { name: /Questions/ })).toHaveValue('What blocks you?');
  expect(
    await dialog.findByText('Fill in the marked fields to see what applying creates.'),
  ).toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Apply' })).toBeDisabled();

  await chooseChannel(dialog, 'general');
  expect(
    await dialog.findByText('Applying creates the parts below, with your rights.'),
  ).toBeInTheDocument();
  const preview = dialog.getByRole('complementary', { name: 'What applying creates' });
  expect(within(preview).getByRole('heading', { name: 'Agent Standup' })).toBeInTheDocument();
  expect(within(preview).getByText('Sum up the answers.')).toBeInTheDocument();
  expect(within(preview).getByText('A key is in place')).toBeInTheDocument();
  expect(within(preview).getByText('Standup joins #general.')).toBeInTheDocument();
  expect(
    within(preview).getByRole('heading', { name: 'Workflow Daily standup' }),
  ).toBeInTheDocument();
  expect(within(preview).getByText('Starts: With /standup')).toBeInTheDocument();
  // The parameter's value is in the step's text, and who pays is named.
  expect(within(preview).getByText('What blocks you?')).toBeInTheDocument();
  expect(within(preview).getByText('#general pays for this step.')).toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Apply' })).toBeEnabled();
});

/** The bodies of the previews asked for from now on. */
function previewsAsked() {
  const bodies: string[] = [];
  const heard = ({ request }: { request: Request }) => {
    if (request.url.endsWith('/agent-template-previews'))
      void request
        .clone()
        .text()
        .then((body) => bodies.push(body));
  };
  server.events.on('request:start', heard);
  onTestFinished(() => {
    server.events.removeListener('request:start', heard);
  });
  return bodies;
}

test('a value the server would refuse is said at its field and never sent', async () => {
  const asked = previewsAsked();
  const dialog = await openStandup();
  const channel = dialog.getByRole('combobox', { name: /Channel of the standup/ });
  await waitFor(() => {
    expect(channel).toHaveAccessibleDescription(/Needed\./);
  });
  await chooseChannel(dialog, 'general');
  await dialog.findByText('Applying creates the parts below, with your rights.');
  expect(asked).toHaveLength(1);

  const questions = dialog.getByRole('textbox', { name: /Questions/ });
  await userEvent.clear(questions);
  expect(questions).toHaveAccessibleDescription(/Needed\./);
  await userEvent.click(questions);
  await userEvent.paste('What {{blocks}} you?');
  expect(questions).toHaveAccessibleDescription(/without \{\{/);
  expect(
    dialog.getByText('Fill in the marked fields to see what applying creates.'),
  ).toBeInTheDocument();
  expect(dialog.queryByRole('heading', { name: 'Agent Standup' })).not.toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Apply' })).toBeDisabled();

  await userEvent.clear(questions);
  await userEvent.click(questions);
  await userEvent.paste('What next?');
  await waitFor(() => {
    expect(dialog.getByRole('button', { name: 'Apply' })).toBeEnabled();
  });
  expect(asked).toHaveLength(2);
  expect(asked.at(-1)).toContain('What next?');
});

test('an agent that exists is asked for before anything is sent', async () => {
  const asked = previewsAsked();
  const dialog = await openStandup();
  await chooseChannel(dialog, 'general');
  await dialog.findByText('Applying creates the parts below, with your rights.');
  await userEvent.click(dialog.getByRole('radio', { name: /An agent that exists/ }));
  expect(await dialog.findByText('Needed.')).toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Apply' })).toBeDisabled();
  expect(asked).toHaveLength(1);
});

test('a part the person may not create shows its refusal, and the template cannot be applied', async () => {
  addChannel('locked', me(), [me()], { id: '0193a5d0-0000-7000-9000-0000000000ff' });
  const dialog = await openStandup();
  await chooseChannel(dialog, 'locked');
  expect(
    await dialog.findByText(
      'You may not create this part, or the API key lacks the scope of its operation.',
    ),
  ).toBeInTheDocument();
  expect(
    dialog.getByText('You cannot apply this template as it is: a part below says why.'),
  ).toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Apply' })).toBeDisabled();
});

test('an end-to-end encrypted channel is not offered', async () => {
  addChannel('vault', me(), [me()], { encrypted: true });
  addChannel('vaulting', me(), [me()]);
  const dialog = await openStandup();
  await userEvent.type(dialog.getByRole('combobox', { name: /Channel of the standup/ }), '#vault');
  expect(await screen.findByRole('option', { name: '#vaulting' })).toBeInTheDocument();
  expect(screen.queryByRole('option', { name: '#vault' })).not.toBeInTheDocument();
});

test('applying sends an Idempotency-Key, shows what it created and lists the applied template', async () => {
  const keys: (string | null)[] = [];
  const heard = ({ request }: { request: Request }) => {
    if (request.method === 'POST' && request.url.endsWith('/applied-agent-templates'))
      keys.push(request.headers.get('Idempotency-Key'));
  };
  server.events.on('request:start', heard);
  const dialog = await openStandup();
  await chooseChannel(dialog, 'general');
  const apply = dialog.getByRole('button', { name: 'Apply' });
  await waitFor(() => {
    expect(apply).toBeEnabled();
  });
  await userEvent.click(apply);
  expect(
    await dialog.findByText('The template is applied. Here is what it created.'),
  ).toBeInTheDocument();
  server.events.removeListener('request:start', heard);
  expect(keys).toHaveLength(1);
  expect(keys[0]).toMatch(/^[0-9a-f-]{36}$/);
  // The mock creates no assistant of its own, so the list does not name it.
  expect(dialog.getByText('#general')).toBeInTheDocument();
  expect(dialog.getByText('Workflow')).toBeInTheDocument();
  expect(dialog.getAllByText('Created')).toHaveLength(3);
  await userEvent.click(dialog.getByRole('button', { name: 'Done' }));

  const applied = await openRecord(
    'Daily standup',
    screen.getByRole('region', { name: 'Applied templates' }),
  );
  expect(applied.getByText('Version 1')).toBeInTheDocument();
  // The channel chosen, and the assistant's membership in it.
  expect(applied.getAllByText('#general')).toHaveLength(2);
  expect(applied.getByText('Yours')).toBeInTheDocument();
});

// Its parts may be refused by now: a channel archived, a right taken.
test('a template opened again asks anew what applying would create', async () => {
  let asked = 0;
  const heard = ({ request }: { request: Request }) => {
    if (!request.url.endsWith('/agent-template-previews')) return;
    void request
      .clone()
      .text()
      .then((body) => {
        if (body.includes(general)) asked += 1;
      });
  };
  server.events.on('request:start', heard);
  renderPage(TemplatesPage);
  for (const times of [1, 2]) {
    const dialog = await openRecord('Daily standup');
    await chooseChannel(dialog, 'general');
    await waitFor(() => {
      expect(asked).toBe(times);
    });
    await userEvent.click(dialog.getByRole('button', { name: 'Close' }));
  }
  server.events.removeListener('request:start', heard);
});

/** Opens a template and chooses #general as its channel. */
async function openFor(template: string, channel: RegExp) {
  renderPage(TemplatesPage);
  const dialog = await openRecord(template);
  const field = dialog.getByRole('combobox', { name: channel });
  await userEvent.type(field, '#general');
  await userEvent.click(await screen.findByRole('option', { name: '#general' }));
  const preview = within(dialog.getByRole('complementary', { name: 'What applying creates' }));
  return { dialog, preview };
}

test('a dashboard shows who reads its data set, that its workflow waits, and its document', async () => {
  const { dialog, preview } = await openFor('Dashboard', /Channel of the dashboard/);
  expect(
    await preview.findByRole('heading', { name: 'Data set Orders per day' }),
  ).toBeInTheDocument();
  expect(preview.getByText('Everyone in the channel')).toBeInTheDocument();
  expect(preview.getByText('time (Time), value (Number)')).toBeInTheDocument();
  expect(
    preview.getByText('Stays turned off until you have checked it and turn it on'),
  ).toBeInTheDocument();
  // The step names the data set applying creates.
  expect(preview.getByText('Orders per day')).toBeInTheDocument();
  expect(preview.getByRole('heading', { name: 'Document Orders per day' })).toBeInTheDocument();
  expect(preview.getByText('A new document in #general.')).toBeInTheDocument();

  await userEvent.click(dialog.getByRole('button', { name: 'Apply' }));
  await dialog.findByText('The template is applied. Here is what it created.');
  expect(dialog.getAllByText('Orders per day')).toHaveLength(2);
  expect(dialog.getByText('Data set')).toBeInTheDocument();
  expect(dialog.getByText('Document')).toBeInTheDocument();
});

/** Opens the template with a new channel and fills in its team and a guest. */
async function openProject() {
  renderPage(TemplatesPage, <MyTopic />);
  const dialog = await openRecord('Project channel');
  await userEvent.type(dialog.getByRole('combobox', { name: /Team/ }), 'Bob');
  await userEvent.click(await screen.findByRole('option', { name: /Backend engineer/ }));
  await userEvent.type(
    dialog.getByRole('textbox', { name: /Guests/ }),
    'eve@client.example{Enter}',
  );
  return dialog;
}

/** Applies it. */
async function applyProject() {
  const dialog = await openProject();
  const preview = dialog.getByRole('complementary', { name: 'What applying creates' });
  await within(preview).findByText('eve@client.example');
  const apply = dialog.getByRole('button', { name: 'Apply' });
  await waitFor(() => {
    expect(apply).toBeEnabled();
  });
  await userEvent.click(apply);
  return within(await dialog.findByRole('region', { name: 'Guests' }));
}

test('a digest of two channels shows a workflow for each, which the person pays', async () => {
  renderPage(TemplatesPage);
  const dialog = await openRecord('Weekly digest');
  const field = dialog.getByRole('combobox', { name: /Channels to read/ });
  for (const name of ['general', 'engineering']) {
    await userEvent.type(field, name);
    await userEvent.click(await screen.findByRole('option', { name: new RegExp(`#${name}`) }));
  }
  for (const name of ['general', 'engineering'])
    expect(
      await dialog.findByRole('heading', { name: `Workflow Weekly digest: ${name}` }),
    ).toBeInTheDocument();
  expect(dialog.getAllByText('Your key or your budget pays for this step.')).toHaveLength(2);
  expect(dialog.getAllByText('Your direct conversation with Weekly digest')).toHaveLength(2);
});

test('an incident companion shows the steps a step repeats, and a value of the run by its step', async () => {
  const { preview } = await openFor('Incident companion', /Channel for incidents/);
  expect(
    await preview.findByRole('heading', { name: 'Step 3: Post a message' }),
  ).toBeInTheDocument();
  expect(preview.getByText('What is the current state?')).toBeInTheDocument();
  expect(preview.getByText('[Trigger: person]: [Trigger: text]')).toBeInTheDocument();
  expect(preview.getByText('[Step 1: message]')).toBeInTheDocument();
  expect(preview.getAllByText('A new document')).toHaveLength(2);
  expect(preview.queryByText(/\{\{/)).not.toBeInTheDocument();
});

test('a retried apply, whose answer has no addresses, still invites the guests', async () => {
  server.use(
    http.post('/applied-agent-templates', async ({ request, response }) => {
      const body = await request.json();
      return response(201).json({
        id: '0190a1b2-0000-7000-8000-000000000001',
        templateId: body.templateId,
        source: 'shipped',
        templateVersion: 1,
        values: {},
        appliedAt: '2026-12-18T09:00:00Z',
        parts: [{ part: 0, kind: 'channel', id: 'c', created: true }],
      });
    }),
    http.post(
      '/applied-agent-templates/{appliedId}/guest-invitations',
      async ({ request, response }) => {
        const { channels } = await request.json();
        return response(200).json({
          items: channels.flatMap((c) =>
            c.addresses.map((email) => ({ email: `${email} at ${String(c.part)}` })),
          ),
        });
      },
    ),
  );
  const guests = await applyProject();
  expect(await guests.findByText('eve@client.example at 0')).toBeInTheDocument();
});

test('when inviting fails, the error is shown with the addresses nobody was invited at', async () => {
  server.use(
    http.post('/applied-agent-templates/{appliedId}/guest-invitations', ({ response }) =>
      response('default').json(problem(500), { status: 500 }),
    ),
  );
  const guests = await applyProject();
  expect(await guests.findByText('Something went wrong. Please try again.')).toBeInTheDocument();
  expect(guests.getByText('eve@client.example')).toBeInTheDocument();
});

test('a template with a new channel shows it with each guest, invites them and gives their links once', async () => {
  const dialog = await openProject();
  const preview = dialog.getByRole('complementary', { name: 'What applying creates' });
  expect(
    await within(preview).findByRole('heading', { name: 'Channel #acme' }),
  ).toBeInTheDocument();
  expect(await within(preview).findByText('eve@client.example')).toBeInTheDocument();
  expect(
    within(preview).getByText('A new private channel, which you will own.'),
  ).toBeInTheDocument();
  expect(within(preview).getByText(/Applying invites these guests/)).toBeInTheDocument();
  // A part in the new channel names it, though it has no id yet.
  expect(within(preview).getByText('Project helper joins #acme.')).toBeInTheDocument();

  const apply = dialog.getByRole('button', { name: 'Apply' });
  await waitFor(() => {
    expect(apply).toBeEnabled();
  });
  await userEvent.click(apply);
  const guests = await dialog.findByRole('region', { name: 'Guests' });
  expect(await within(guests).findByText('eve@client.example')).toBeInTheDocument();
  expect(guests).toHaveTextContent(/aiyori\.example\/invite/);
  await userEvent.click(dialog.getByRole('button', { name: 'Done' }));

  // The applied template says how many were invited, never whom.
  const applied = await openRecord(
    'Project channel',
    screen.getByRole('region', { name: 'Applied templates' }),
  );
  expect(await applied.findByText('1 invitation')).toBeInTheDocument();
  expect(applied.queryByText('eve@client.example')).not.toBeInTheDocument();
});
