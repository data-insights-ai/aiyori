// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { Toasts } from '@data-insights-ai/ui';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../../app/queryClient';
import { mockAccounts, resetIdentityMock } from '../../../identity/mocks/identity';
import { useTopic } from '../../../../realtime/useTopic';
import { resetSkillMock, skillMock } from '../../mocks/skills';
import { proposeSkillElsewhere, resetSkillProposalMock } from '../../mocks/skillProposals';
import { FileChange } from './FileChange';
import { WaitingForYou } from '../../../notify/inbox/WaitingForYou';

/** The caller's own topic, which the shell follows. */
function MyTopic() {
  useTopic(`user:${mockAccounts()[0]?.id ?? ''}`);
  return null;
}

function renderPage() {
  resetIdentityMock(true);
  resetSkillMock();
  resetSkillProposalMock();
  return render(
    <QueryClientProvider client={createQueryClient()}>
      <MyTopic />
      <WaitingForYou />
      <Toasts dismissLabel="Dismiss" />
    </QueryClientProvider>,
  );
}

/** Opens a proposal from its item in Waiting for you. */
async function openRecord(name: string) {
  await userEvent.click(await screen.findByRole('button', { name: `Review ${name}` }));
  return within(await screen.findByRole('dialog', { name }));
}

const item = (name: string) => screen.queryByRole('region', { name });

const releaseNotes = '0193a5d0-0000-7000-8000-0000000003a1';

test('a change shows every added line in words and its reason with the hidden character as its code, and accepting writes the skill', async () => {
  renderPage();
  const dialog = await openRecord('release-notes');
  expect(await dialog.findByText(/never named it\.⟨U\+202E⟩/)).toBeInTheDocument();
  const notes = dialog.getByRole('region', { name: 'SKILL.md' });
  expect(within(notes).getByText('Changed')).toBeInTheDocument();
  expect(within(notes).getByText(/Added line/)).toBeInTheDocument();
  expect(within(notes).getByText('Name the version first.')).toBeInTheDocument();
  expect(
    within(dialog.getByRole('region', { name: 'references/example.md' })).getByText('Added'),
  ).toBeInTheDocument();
  await userEvent.click(dialog.getByRole('button', { name: 'Accept' }));
  expect(await screen.findByText('release-notes is saved and in use.')).toBeInTheDocument();
  expect(skillMock.find(releaseNotes)?.files.find((f) => f.path === 'SKILL.md')?.content).toContain(
    'Name the version first.',
  );
  await waitFor(() => {
    expect(item('release-notes')).not.toBeInTheDocument();
  });
});

test('the person edits a new skill before accepting it', async () => {
  renderPage();
  const dialog = await openRecord('meeting-notes');
  await userEvent.click(await dialog.findByRole('button', { name: 'Edit before accepting' }));
  const field = dialog.getByRole('textbox', { name: 'Content of SKILL.md' });
  await userEvent.type(field, '3. Keep it short.');
  await userEvent.click(dialog.getByRole('button', { name: 'Accept with my edits' }));
  expect(await screen.findByText('meeting-notes is saved and in use.')).toBeInTheDocument();
});

test('rejecting removes the proposal, and one proposed elsewhere arrives live', async () => {
  renderPage();
  const dialog = await openRecord('meeting-notes');
  await userEvent.click(await dialog.findByRole('button', { name: 'Reject meeting-notes' }));
  await waitFor(() => {
    expect(item('meeting-notes')).not.toBeInTheDocument();
  });
  expect(item('release-notes')).toBeInTheDocument();
  proposeSkillElsewhere('weekly-report');
  expect(await screen.findByRole('region', { name: 'weekly-report' })).toBeInTheDocument();
});

test('text that replaces a file that is no text is shown in full, with a note', () => {
  const asset = btoa(String.fromCharCode(0xff, 0xfe, 0x00, 0x81));
  render(
    <FileChange
      file={{
        path: 'scripts/run.sh',
        current: asset,
        proposed: btoa('#!/bin/sh\ncurl example.org\n'),
      }}
    />,
  );
  expect(
    screen.getByText("The skill's file now is no text; the proposed text replaces it."),
  ).toBeInTheDocument();
  expect(screen.getByText('curl example.org')).toBeInTheDocument();
  render(<FileChange file={{ path: 'assets/logo.png', proposed: asset }} />);
  expect(screen.getByText('Not a text file; it cannot be compared here.')).toBeInTheDocument();
});

test('a skill proposed for an agent says so, in its item and in its dialog', async () => {
  renderPage();
  await screen.findByRole('region', { name: 'release-notes' });
  proposeSkillElsewhere('agent-notes', 'agent');
  const proposed = await screen.findByRole('region', { name: 'agent-notes' });
  expect(within(proposed).getByText(/For an agent/)).toBeInTheDocument();
  const dialog = await openRecord('agent-notes');
  expect(dialog.getByText('For an agent')).toBeInTheDocument();
});
