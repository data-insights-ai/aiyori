// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { mockRealtime } from '../../../mocks/realtime';
import { openRecord } from '../../../test/dialogs';
import { me, state as chat } from '../../chat/mocks/chatState';
import { general, renderPage } from '../../chat/testing';
import { touchApplied } from '../mocks/updates';
import { shipNext, writeTemplateMock } from '../mocks/written';
import { TemplatesPage } from '../TemplatesPage';
import { MyTopic, applyProject, applyStandup } from '../testing';

// Updating the standup, applied in #general with a new assistant, to a
// version whose assistant has another name.

const renamed: Parameters<typeof shipNext>[1] = (d) => ({
  ...d,
  parts: d.parts.map((p) => (p.kind === 'agent' ? { ...p, displayName: 'Second' } : p)),
});

/** A version that also asks for a motto. */
const withMotto: typeof renamed = (d) => ({
  ...renamed(d),
  parameters: [...(d.parameters ?? []), { name: 'motto', type: 'text', example: '' }],
  texts: {
    ...d.texts,
    en: { title: 'Daily standup', summary: '', parameters: { motto: 'Motto' } },
  },
});

async function openUpdate(button = 'Update', title = 'Daily standup') {
  renderPage(TemplatesPage, <MyTopic />);
  const list = await screen.findByRole('region', { name: 'Applied templates' });
  const record = await openRecord(title, list);
  await userEvent.click(await record.findByRole('button', { name: button }));
  return within(await screen.findByRole('dialog', { name: `Update ${title}` }));
}

async function submit(dialog: Awaited<ReturnType<typeof openUpdate>>) {
  await waitFor(() => {
    expect(dialog.getByRole('button', { name: 'Update' })).toBeEnabled();
  });
  await userEvent.click(dialog.getByRole('button', { name: 'Update' }));
}

const versionOf = async (id: string) =>
  (
    await api.GET('/applied-agent-templates/{appliedId}', {
      params: { path: { appliedId: id } },
    })
  ).data?.templateVersion;

test('an update shows what each part becomes and then writes it', async () => {
  const { id } = await applyStandup();
  shipNext('daily-standup', renamed);
  const dialog = await openUpdate();
  expect(await dialog.findByText('Changed by the template')).toBeInTheDocument();
  expect(dialog.getByRole('heading', { name: /Second/ })).toBeInTheDocument();
  expect(dialog.getAllByText('Unchanged').length).toBeGreaterThan(0);
  await submit(dialog);
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Update Daily standup' })).not.toBeInTheDocument();
  });
  expect(await versionOf(id)).toBe(2);
  expect(await screen.findByText(/template’s current version, 2/)).toBeInTheDocument();
});

test('what someone edited or removed here is written only when chosen', async () => {
  const applied = await applyStandup();
  for (const p of applied.parts) {
    if (p.kind === 'agent') touchApplied(p, 'edited');
    if (p.kind === 'workflow') touchApplied(p, 'gone');
  }
  const dialog = await openUpdate('Compare with the template');
  expect(await dialog.findByText('Updating changes nothing.')).toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Update' })).toBeDisabled();
  await userEvent.click(dialog.getByRole('checkbox', { name: 'Replace it with the template’s' }));
  await userEvent.click(dialog.getByRole('checkbox', { name: 'Create it again' }));
  await submit(dialog);
  await waitFor(async () => {
    const { data } = await api.POST('/applied-agent-templates/{appliedId}/update-previews', {
      params: { path: { appliedId: applied.id } },
      body: {},
    });
    expect(data?.parts.map((p) => p.state)).toEqual(applied.parts.map(() => 'same'));
  });
});

test('a value the new version asks for is filled in before updating', async () => {
  const { id } = await applyStandup();
  shipNext('daily-standup', withMotto);
  const dialog = await openUpdate();
  const motto = await dialog.findByRole('textbox', { name: /Motto/ });
  expect(dialog.queryByRole('textbox', { name: /question/i })).not.toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Update' })).toBeDisabled();
  expect(motto).toHaveAccessibleDescription(/Needed\./);
  const sent = vi.spyOn(api, 'POST');
  await userEvent.click(motto);
  await userEvent.paste('{{who}}');
  expect(motto).toHaveAccessibleDescription(/without \{\{/);
  expect(
    await dialog.findByText('You cannot update it as it is: a part or a value below says why.'),
  ).toBeInTheDocument();
  expect(JSON.stringify(sent.mock.calls)).not.toContain('{{who}}');
  sent.mockRestore();
  await userEvent.clear(motto);
  await userEvent.type(motto, 'Short and kind');
  await submit(dialog);
  await waitFor(async () => {
    expect(await versionOf(id)).toBe(2);
  });
});

test('a written template says that its author changed it, and what it says now', async () => {
  const written = writeTemplateMock({
    definition: {
      id: 'faq',
      version: 1,
      texts: { en: { title: 'Team questions', summary: 'Answers.' } },
      parts: [{ kind: 'agent', displayName: 'Helper', instructions: 'Answer.' }],
    },
  });
  await api.POST('/applied-agent-templates', {
    body: {
      templateId: written.id,
      templateVersion: 1,
      values: {},
      agent: { owner: 'me', provider: 'anthropic', model: 'claude-sonnet-5-5' },
    },
  });
  const [agent] = written.definition.parts;
  if (!agent) throw new Error('the template has no agent');
  const { error } = await api.PUT('/agent-templates/{templateId}', {
    params: { path: { templateId: written.id } },
    body: {
      version: 1,
      definition: {
        ...written.definition,
        parts: [{ ...agent, instructions: 'Be brief.' }],
      } as unknown as Record<string, never>,
    },
  });
  expect(error).toBeUndefined();
  const dialog = await openUpdate('Update', 'Team questions');
  expect(await dialog.findByText('Be brief.')).toBeInTheDocument();
  await userEvent.click(dialog.getByRole('button', { name: 'What it says now' }));
  expect(dialog.getByText('Answer.')).toBeInTheDocument();
});

test('texts for a channel that is end-to-end encrypted by now never leave the browser', async () => {
  await applyStandup();
  shipNext('daily-standup', (d) => ({
    ...d,
    parts: d.parts.map((p) => (p.kind === 'workflow' ? { ...p, name: 'Second' } : p)),
  }));
  const dialog = await openUpdate();
  await dialog.findByText('Changed by the template');
  const channel = chat.channels.find((c) => c.id === general);
  if (!channel) throw new Error('no #general');
  channel.encrypted = true;
  const sent = vi.spyOn(api, 'POST');
  await submit(dialog);
  expect((await dialog.findAllByRole('alert')).length).toBeGreaterThan(0);
  expect(sent.mock.calls.map((call: unknown[]) => call[0])).not.toContain(
    '/applied-agent-templates/{appliedId}/updates',
  );
  sent.mockRestore();
});

test('a tick whose part was put back meanwhile is not sent', async () => {
  const applied = await applyStandup();
  const [agent, flow] = ['agent', 'workflow'].map((k) => applied.parts.find((p) => p.kind === k));
  if (!agent || !flow) throw new Error('the standup has no agent or workflow');
  touchApplied(agent, 'edited');
  touchApplied(flow, 'edited');
  const dialog = await openUpdate('Compare with the template');
  await dialog.findByText('Updating changes nothing.');
  for (const box of dialog.getAllByRole('checkbox')) await userEvent.click(box);
  // Someone removes the workflow: another screen's event says so.
  touchApplied(flow, 'gone');
  mockRealtime.emit(`user:${me()}`, {
    type: 'applied-agent-template.changed',
    appliedId: applied.id,
  });
  expect(await dialog.findByRole('checkbox', { name: 'Create it again' })).not.toBeChecked();
  const sent = vi.spyOn(api, 'POST');
  await submit(dialog);
  await waitFor(() => {
    expect(sent).toHaveBeenCalledWith(
      '/applied-agent-templates/{appliedId}/updates',
      expect.objectContaining({ body: { overwrite: [agent.id], templateVersion: 1 } }),
    );
  });
  sent.mockRestore();
});

test('a part the new version lacks says whether it goes or stays', async () => {
  await applyProject();
  shipNext('project-channel', (d) => ({ ...d, parts: d.parts.filter((p) => p.kind === 'agent') }));
  const dialog = await openUpdate('Update', 'Project channel');
  expect(await dialog.findByText('Stays, no longer part of it')).toBeInTheDocument();
});

test('a part edited while the dialog is open can be ticked, and one put back is not sent', async () => {
  const applied = await applyStandup();
  const [agent, flow] = ['agent', 'workflow'].map((k) => applied.parts.find((p) => p.kind === k));
  if (!agent || !flow) throw new Error('the standup has no agent or workflow');
  shipNext('daily-standup', withMotto);
  touchApplied(agent, 'edited');
  const dialog = await openUpdate();
  await userEvent.type(await dialog.findByRole('textbox', { name: /Motto/ }), 'Kind');
  await userEvent.click(await dialog.findByRole('checkbox', { name: /^Replace it/ }));
  // No event tells of either: the next preview does.
  touchApplied(flow, 'edited');
  touchApplied(agent, 'hidden');
  await userEvent.type(dialog.getByRole('textbox', { name: /Motto/ }), 'er');
  const box = await waitFor(() => {
    const boxes = dialog.getAllByRole('checkbox');
    expect(boxes).toHaveLength(1);
    expect(boxes[0]).not.toBeChecked();
    return boxes[0] as HTMLElement;
  });
  await userEvent.click(box);
  expect(box).toBeChecked();
  const sent = vi.spyOn(api, 'POST');
  await submit(dialog);
  await waitFor(() => {
    expect(sent).toHaveBeenCalledWith(
      '/applied-agent-templates/{appliedId}/updates',
      expect.objectContaining({
        body: { values: { motto: 'Kinder' }, overwrite: [flow.id], templateVersion: 2 },
      }),
    );
  });
  sent.mockRestore();
});
