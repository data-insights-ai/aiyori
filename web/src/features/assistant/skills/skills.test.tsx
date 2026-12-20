// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderPage as renderOne } from '../../chat/testing';

import { openNew, openRecord } from '../../../test/dialogs';
import { mockAccounts } from '../../identity/mocks/identity';
import { approveSkillElsewhere, resetSkillMock } from '../mocks/skills';
import { resetSkillProposalMock } from '../mocks/skillProposals';
import { useTopic } from '../../../realtime/useTopic';
import { MyAgentRulesPage, OrganizationAgentRulesPage } from '../agentrules';

/** The caller's own topic, which the shell follows. */
function MyTopic() {
  useTopic(`user:${mockAccounts()[0]?.id ?? ''}`);
  return null;
}

/** Renders Page in a router with fresh skills, following Ada's topic. */
function renderPage(Page: () => React.ReactNode) {
  resetSkillMock();
  return renderOne(Page, <MyTopic />);
}

/** A folder as the browser's folder picker hands it over. */
function folder(name: string, skill: string) {
  const file = new File([skill], 'SKILL.md', { type: 'text/markdown' });
  Object.defineProperty(file, 'webkitRelativePath', { value: `${name}/SKILL.md` });
  return file;
}

const skill = (name: string) =>
  `---\nname: ${name}\ndescription: Writes the weekly summary.\n---\nKeep it to five lines.\n`;

async function chooseFolder(file: File) {
  const input = document.querySelector<HTMLInputElement>('input[webkitdirectory]');
  if (!input) throw new Error('no folder input');
  await userEvent.upload(input, file);
}

test('an admin reviews and approves a skill with scripts, which waited for an admin, but replaces none of a person', async () => {
  renderPage(OrganizationAgentRulesPage);
  // An admin replaces the organization's skills.
  let notes = await openRecord('release-notes');
  expect(notes.getByText('Approved')).toBeInTheDocument();
  expect(
    notes.getByRole('button', { name: 'Upload new files for release-notes' }),
  ).toBeInTheDocument();
  await userEvent.click(notes.getByRole('button', { name: 'Close' }));

  await userEvent.click(screen.getByRole('tab', { name: "People's" }));
  notes = await openRecord('standup-summary');
  expect(notes.getByText('Has scripts')).toBeInTheDocument();
  expect(notes.getByText('0.5 CPU, 512 MiB, up to 60 s per run')).toBeInTheDocument();
  expect(notes.getByText('Waiting for approval')).toBeInTheDocument();
  // A skill that waits for the reader opens on its review.
  expect(await notes.findByText('Run scripts/collect.sh.')).toBeInTheDocument();
  expect(notes.getByText('scripts/collect.sh')).toBeInTheDocument();
  // An admin may not change a person's private answers.
  expect(
    notes.queryByRole('button', { name: 'Upload new files for standup-summary' }),
  ).not.toBeInTheDocument();
  await userEvent.click(notes.getByRole('button', { name: 'Approve standup-summary' }));
  expect(await notes.findByText('Approved')).toBeInTheDocument();
});

test('a person adds a skill from a folder, and a folder of another name is refused with the reason', async () => {
  renderPage(MyAgentRulesPage);
  expect(await screen.findByText('No skills yet')).toBeInTheDocument();
  const form = await openNew('Add a skill');
  await chooseFolder(folder('notes', skill('weekly-summary')));
  expect(form.getByText('Folder notes, one file')).toBeInTheDocument();
  await userEvent.click(form.getByRole('button', { name: 'Upload' }));
  expect(await form.findByText("The folder notes must have the skill's name.")).toBeInTheDocument();

  await chooseFolder(folder('weekly-summary', skill('weekly-summary')));
  await userEvent.click(form.getByRole('button', { name: 'Upload' }));
  const added = await openRecord('weekly-summary');
  expect(added.getByText('Waiting for approval')).toBeInTheDocument();
  await userEvent.click(await added.findByRole('button', { name: 'Approve weekly-summary' }));
  expect(await added.findByText('Approved')).toBeInTheDocument();
});

test('a skill another admin approved shows approved without reload', async () => {
  renderPage(OrganizationAgentRulesPage);
  await userEvent.click(await screen.findByRole('tab', { name: "People's" }));
  const people = screen.getByRole('tabpanel', { name: "People's" });
  expect(await within(people).findByText('Waiting for approval')).toBeInTheDocument();
  approveSkillElsewhere('standup-summary');
  expect(await within(people).findByText('Approved')).toBeInTheDocument();
});

test('the skills say how many proposals of assistants wait, with the way to them', async () => {
  resetSkillProposalMock();
  renderPage(OrganizationAgentRulesPage);
  expect(
    await screen.findByText('2 skill proposals from assistants wait for you.'),
  ).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Review the proposals' })).toHaveAttribute(
    'href',
    '/settings/ai/skill-proposals',
  );
});
