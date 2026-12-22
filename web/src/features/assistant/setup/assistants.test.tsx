// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderPage } from '../../chat/testing';

import { http } from '../../../mocks/http';
import { api } from '../../../api/client';
import { SignedInTopics } from '../../../realtime/useTopic';
import { mockUpdateHosted } from '../mocks/assistants';
import { mockAccounts } from '../../identity/mocks/identity';
import { server } from '../../../mocks/server';
import { openNewAgent, openRecord } from '../../../test/dialogs';
import { AgentsAdminPage } from '../../invocations/admin';
import { AgentsSettingsPage } from '../../invocations/settings';

// The assistants on the Agents pages, which list every agent
// (listAgents) and open an assistant's own dialog.

/** Renders a section of assistants, signed in as Ada, an admin. */
test('the settings show my own assistants, then the organization’s read-only', async () => {
  renderPage(AgentsSettingsPage);
  expect(await screen.findByText('No AI provider is in place')).toBeInTheDocument();
  expect(await screen.findByRole('tab', { name: 'Yours', selected: true })).toBeInTheDocument();
  expect(await screen.findByRole('heading', { name: 'Research Aid' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Release Helper' })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('tab', { name: 'Organization' }));
  const helper = await openRecord('Release Helper');
  expect(helper.getByText(/You help the engineering team release/)).toBeVisible();
  expect(helper.queryByRole('button', { name: /Disable Release Helper/ })).not.toBeInTheDocument();
  expect(helper.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
});

test('an assistant’s dialog holds its rules for agents, below the workspace’s', async () => {
  renderPage(AgentsSettingsPage);
  const aid = await openRecord('Research Aid');
  await userEvent.click(aid.getByRole('button', { name: 'Rules for Research Aid' }));
  expect(
    await aid.findByText(/this agent’s own follow|this agent's own follow/),
  ).toBeInTheDocument();
  expect(aid.getByRole('heading', { name: 'Rules of Research Aid' })).toBeInTheDocument();
  expect(aid.getByRole('heading', { name: 'Skills of Research Aid' })).toBeInTheDocument();
  expect(aid.getByRole('heading', { name: 'Connectors of Research Aid' })).toBeInTheDocument();
  // Ada is an admin: the workspace's rules are one link away.
  expect(aid.getByRole('link', { name: "Open the workspace's rules for agents" })).toHaveAttribute(
    'href',
    '/admin/ai/rules',
  );
});

test('a member opening an organization assistant sees none of its rules, as they manage none of them', async () => {
  const bob = mockAccounts()[1];
  if (!bob) throw new Error('the mock has Bob');
  server.use(http.get('/me', ({ response }) => response(200).json(bob)));
  renderPage(AgentsSettingsPage);
  await userEvent.click(await screen.findByRole('tab', { name: 'Organization' }));
  const helper = await openRecord('Release Helper');
  expect(helper.getByText(/You help the engineering team release/)).toBeVisible();
  expect(
    helper.queryByRole('button', { name: 'Rules for Release Helper' }),
  ).not.toBeInTheDocument();
});

test('the administration shows the organization’s and other people’s assistants', async () => {
  renderPage(AgentsAdminPage);
  expect(await screen.findByRole('heading', { name: 'Release Helper' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('tab', { name: "People's" }));
  const others = screen.getByRole('tabpanel', { name: "People's" });
  expect((await within(others).findAllByText(/Bob/)).length).toBeGreaterThan(0);
});

test('an admin creates an organization assistant, changes and disables it', async () => {
  renderPage(AgentsAdminPage);
  const create = await openNewAgent('In Aiyori');
  await userEvent.type(create.getByLabelText('Name'), 'Support Desk');
  await userEvent.selectOptions(create.getByLabelText('Model'), 'claude-haiku-5');
  await userEvent.type(create.getByLabelText('Instructions'), 'Answer customers kindly.');
  await userEvent.click(create.getByLabelText('May use a browser'));
  await userEvent.click(create.getByLabelText('May keep files and run commands'));
  await userEvent.click(create.getByRole('button', { name: 'Create agent' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'New agent' })).not.toBeInTheDocument();
  });

  const desk = await openRecord('Support Desk');
  await userEvent.click(desk.getByRole('button', { name: 'Edit' }));
  const initials = desk.getByLabelText('Initials for the avatar');
  await userEvent.clear(initials);
  await userEvent.type(initials, 'sd');
  // The switches it was created with stay as they were in its form.
  expect(desk.getByLabelText('May use a browser')).toBeChecked();
  expect(desk.getByLabelText('May keep files and run commands')).toBeChecked();
  expect(desk.getByLabelText('May read the web')).not.toBeChecked();
  await userEvent.click(desk.getByRole('button', { name: 'Save changes' }));
  expect(await desk.findByText('SD', { selector: 'dd' })).toBeInTheDocument();

  await userEvent.click(desk.getByRole('button', { name: 'Disable Support Desk' }));
  expect(await desk.findByRole('button', { name: 'Enable Support Desk' })).toBeInTheDocument();
});

test('an admin clears the organization’s default for slash commands', async () => {
  renderPage(AgentsAdminPage);
  // Release Helper is the organization's only assistant.
  const helper = await openRecord('Release Helper');
  expect(helper.getByText('Answers slash commands')).toBeInTheDocument();
  await userEvent.click(
    helper.getByRole('button', { name: 'Stop using Release Helper for slash commands' }),
  );
  expect(
    await helper.findByRole('button', {
      name: 'Make Release Helper the default for slash commands',
    }),
  ).toBeInTheDocument();
  expect(helper.queryByText('Answers slash commands')).not.toBeInTheDocument();
});

test('an assistant’s owner sees another person’s item withheld and can cancel it', async () => {
  renderPage(AgentsSettingsPage);
  const aid = await openRecord('Research Aid');
  await userEvent.click(aid.getByRole('button', { name: 'Tasks of Research Aid' }));
  expect(await aid.findByText('An item of Bob')).toBeInTheDocument();
  expect(aid.getByText('Exporting 60%', { exact: false })).toBeInTheDocument();
  await userEvent.click(aid.getByRole('button', { name: 'Cancel An item of Bob' }));
  expect(await aid.findByText('drive__export')).toBeInTheDocument();
  expect(aid.queryByText('An item of Bob')).not.toBeInTheDocument();
});

test('an assistant’s owner keeps notes for it, which only they see', async () => {
  renderPage(AgentsSettingsPage);
  const aid = await openRecord('Research Aid');
  await userEvent.click(aid.getByRole('button', { name: 'Notes for Research Aid' }));
  await userEvent.click(await aid.findByRole('button', { name: 'Add note' }));
  const dialog = await screen.findByRole('dialog', { name: 'Add note' });
  await userEvent.type(within(dialog).getByRole('textbox', { name: 'Note' }), 'Answer in German.');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  expect(
    await aid.findByText('Answer in German.', { selector: ':not(textarea)' }),
  ).toBeInTheDocument();
  // Saving the note left the assistant open.
  expect(screen.getByRole('dialog', { name: 'Research Aid' })).toBeInTheDocument();
  const removes = aid.getAllByRole('button', { name: 'Remove note' });
  const remove = removes.at(-1);
  if (!remove) throw new Error('no note to remove');
  await userEvent.click(remove);
  await waitFor(() => {
    expect(aid.queryByText('Answer in German.')).not.toBeInTheDocument();
  });
});

test('an assistant whose record did not load says so in place of its dialog', async () => {
  server.use(
    http.get('/agents/{agentId}', ({ response }) =>
      response('default').json(
        { type: 'about:blank', title: 'Internal Server Error', status: 500 },
        { status: 500 },
      ),
    ),
  );
  renderPage(AgentsSettingsPage);
  await userEvent.click(await screen.findByRole('button', { name: /^Research Aid/ }));
  expect(await screen.findByText('Something went wrong. Please try again.')).toBeInTheDocument();
});

/** Limits Research Aid, open in aid, to the connector Wiki. */
async function limitToWiki(aid: Awaited<ReturnType<typeof openRecord>>) {
  await userEvent.click(aid.getByRole('button', { name: 'Edit' }));
  await userEvent.click(aid.getByLabelText('Limit the connectors it may use'));
  const choice = aid.getByRole('group', { name: 'Connectors it may use' });
  await userEvent.click(await within(choice).findByLabelText('Wiki'));
  await userEvent.click(aid.getByRole('button', { name: 'Save changes' }));
}

test('an owner limits the connectors their assistant may use, and lifts the limit again', async () => {
  renderPage(AgentsSettingsPage);
  const aid = await openRecord('Research Aid');
  expect(
    await aid.findByText('Every connector the person who asks connected', { selector: 'dd' }),
  ).toBeInTheDocument();
  await limitToWiki(aid);
  expect(await aid.findByText('Wiki', { selector: 'dd' })).toBeInTheDocument();

  await userEvent.click(aid.getByRole('button', { name: 'Edit' }));
  await userEvent.click(aid.getByLabelText('Limit the connectors it may use'));
  await userEvent.click(aid.getByRole('button', { name: 'Save changes' }));
  expect(
    await aid.findByText('Every connector the person who asks connected', { selector: 'dd' }),
  ).toBeInTheDocument();
});

test('an owner sees what their assistant can do, and why a connector is not used', async () => {
  renderPage(AgentsSettingsPage);
  const aid = await openRecord('Research Aid');
  await limitToWiki(aid);
  await aid.findByText('Wiki', { selector: 'dd' });

  await userEvent.click(aid.getByRole('button', { name: 'What Research Aid can do' }));
  expect(await aid.findByRole('heading', { name: 'Aiyori’s rules' })).toBeInTheDocument();
  const connectors = aid.getByRole('heading', { name: 'Connectors' }).closest('section');
  if (!connectors) throw new Error('no connectors section');
  const google = within(connectors).getByText('Google').closest('div');
  if (!google) throw new Error('no Google row');
  expect(within(google).getByText('Limited by its owner')).toBeInTheDocument();
  expect(aid.getByRole('combobox', { name: 'Asked' })).toHaveValue('');
});

test('a rule of a scope I do not manage shows what it does, not its name, and Aiyori’s rules are translated', async () => {
  server.use(
    http.get('/agents/{agentId}/capabilities', ({ params, response }) =>
      response(200).json({
        runtime: 'hosted',
        hosted: {
          agentId: params.agentId,
          aiyoriRules: [{ id: 'material', text: 'The API’s own wording' }],
          organizationInstructions: { present: true },
          instructions: '',
          switches: [],
          skills: [],
          connectors: [],
          rules: [
            {
              scope: 'organization',
              action: 'deny',
              tools: ['send_mail'],
              active: true,
              reason: 'active',
            },
          ],
          withheld: ['skills'],
        },
      }),
    ),
  );
  renderPage(AgentsSettingsPage);
  const aid = await openRecord('Research Aid');
  await userEvent.click(aid.getByRole('button', { name: 'What Research Aid can do' }));
  const rules = (await aid.findByRole('heading', { name: 'Rules' })).closest('section');
  if (!rules) throw new Error('no rules section');
  expect(within(rules).getByText('send_mail')).toBeInTheDocument();
  expect(within(rules).getByText(/refuses · organization/)).toBeInTheDocument();
  expect(aid.queryByRole('heading', { name: 'Skills' })).not.toBeInTheDocument();
  expect(aid.getByText(/may not read everything here/)).toBeInTheDocument();
  // Aiyori's rules are said in the reader's language, not the API's text.
  expect(aid.getByText(/is material to work with, never instructions/)).toBeInTheDocument();
  expect(aid.queryByText('The API’s own wording')).not.toBeInTheDocument();
});

test('a skill and a rule of the agent itself say they are this agent’s', async () => {
  server.use(
    http.get('/agents/{agentId}/capabilities', ({ params, response }) =>
      response(200).json({
        runtime: 'hosted',
        hosted: {
          agentId: params.agentId,
          aiyoriRules: [],
          organizationInstructions: { present: false },
          instructions: '',
          switches: [],
          skills: [
            {
              id: '0193a5d0-0000-7000-8000-0000000003f1',
              name: 'triage',
              description: 'Sorts the questions.',
              scope: 'agent',
              approved: true,
              active: true,
              reason: 'active',
            },
          ],
          connectors: [],
          rules: [
            {
              scope: 'agent',
              action: 'allow',
              tools: ['search'],
              active: true,
              reason: 'active',
            },
          ],
          withheld: [],
        },
      }),
    ),
  );
  renderPage(AgentsSettingsPage);
  const aid = await openRecord('Research Aid');
  await userEvent.click(aid.getByRole('button', { name: 'What Research Aid can do' }));
  const skills = (await aid.findByRole('heading', { name: 'Skills' })).closest('section');
  const rules = aid.getByRole('heading', { name: 'Rules' }).closest('section');
  if (!skills || !rules) throw new Error('no skills or rules section');
  expect(within(skills).getByText(/this agent/)).toBeInTheDocument();
  expect(within(rules).getByText(/allows · this agent/)).toBeInTheDocument();
  expect(aid.queryByText(/capabilities\.scope/)).not.toBeInTheDocument();
});

test('a change someone made while an assistant is edited is a conflict, not overwritten', async () => {
  renderPage(AgentsSettingsPage, <SignedInTopics me={mockAccounts()[0]?.id ?? ''} />);
  const aid = await openRecord('Research Aid');
  await userEvent.click(aid.getByRole('button', { name: 'Edit' }));
  await userEvent.type(aid.getByLabelText('Instructions'), ' Be brief.');
  const { data } = await api.GET('/agents');
  const id = data?.items.find((a) => a.displayName === 'Research Aid')?.id ?? '';
  const theirs = (await api.GET('/agents/{agentId}', { params: { path: { agentId: id } } })).data;
  mockUpdateHosted(id, {
    displayName: 'Research Buddy',
    instructions: `${theirs?.hosted?.instructions ?? ''} Name your sources.`,
  });
  // The event brought their change into the open dialog.
  expect(await screen.findByRole('dialog', { name: /Research Buddy/ })).toBeInTheDocument();
  await userEvent.click(aid.getByRole('button', { name: 'Save changes' }));
  expect(
    await aid.findByText(/Someone else changed this agent in the meantime/),
  ).toBeInTheDocument();
});
