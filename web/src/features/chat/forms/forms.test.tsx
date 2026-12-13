// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../mocks/chatState';
import { forms } from '../mocks/formState';
import { mockFormAnswerFromBob } from '../mocks/forms';
import { mockRealtime } from '../../../mocks/realtime';
import { engineering, renderChat } from '../testing';

// #engineering on the mocks (src/features/chat/mocks/chatSeedExtras.ts): the deploy
// bot's message asks to promote v0.4, with a note, a required choice of
// when, and Approve and Reject.

async function deployForm() {
  renderChat(`/channels/${engineering}`);
  return screen.findByRole('form', { name: 'Form from Deploy bot' });
}

const deployMessage = () =>
  state.messages.find((m) => m.markdown.startsWith('**Deployed**'))?.id ?? '';

test('the form is the design system, labelled, and answered once by keyboard', async () => {
  const form = await deployForm();
  expect(
    within(form).getByRole('heading', { name: 'Promote v0.4 to production?', level: 3 }),
  ).toBeInTheDocument();
  expect(within(form).getByRole('table', { name: 'Table from Deploy bot' })).toBeInTheDocument();
  const note = within(form).getByRole('textbox', { name: 'Note for the release log' });
  const when = within(form).getByRole('group', { name: /When/ });

  // The choice is required: pressing Approve without it sends nothing.
  await userEvent.click(within(form).getByRole('button', { name: 'Approve' }));
  expect(forms.get(deployMessage())?.answers).toHaveLength(0);

  await userEvent.type(note, 'Smoke tests passed');
  await userEvent.click(within(when).getByRole('radio', { name: 'Tonight' }));
  within(form).getByRole('button', { name: 'Approve' }).focus();
  await userEvent.keyboard('{Enter}');

  // The status says "Sending" until the answer is stored and read back,
  // which takes longer than the key press.
  await waitFor(() => {
    expect(within(form).getByRole('status')).toHaveTextContent('You answered: Approve');
  });
  expect(within(form).getByRole('button', { name: 'Approve' })).toBeDisabled();
  expect(note).toHaveAttribute('readonly');
  expect(forms.get(deployMessage())?.answers[0]).toMatchObject({
    action: 'approve',
    values: { note: { text: 'Smoke tests passed' }, window: { selected: ['tonight'] } },
  });
});

test("someone else's answer reaches every screen live and closes the form", async () => {
  const form = await deployForm();
  // The live region is there before anything is said, so the answer is heard.
  expect(within(form).getByRole('status')).toHaveTextContent('');
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`channel:${engineering}`);
  });
  mockFormAnswerFromBob(deployMessage());
  await waitFor(() => {
    expect(within(form).getByRole('status')).toHaveTextContent(/^Bob\b.*answered: Approve/);
  });
  expect(within(form).getByRole('status')).toHaveTextContent('This form takes no more answers.');
  expect(within(form).getByRole('button', { name: 'Reject' })).toBeDisabled();
});

test('a refused answer says why in the reader’s language, not the server’s', async () => {
  const form = await deployForm();
  await userEvent.click(within(form).getByRole('radio', { name: 'Now' }));
  // Closed meanwhile, before this screen heard of it.
  const f = forms.get(deployMessage());
  if (f) f.closedAt = new Date().toISOString();
  await userEvent.click(within(form).getByRole('button', { name: 'Approve' }));
  expect(
    await within(form).findByText('This form takes no more answers, or you answered it already.'),
  ).toBeInTheDocument();
  expect(form).not.toHaveTextContent('Conflict');
});
