// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { addMessage, me } from '../../chat/mocks/chatState';
import { general, renderChat } from '../../chat/testing';
import { mockReleaseHelper } from '../../assistant/mocks/assistants';
import { mockConnectGoogle } from '../../connectors/mocks/connectors';
import { keptDrafts } from '../mocks/myMail';
import { matchOnly } from '../../../test/media';
import { answerMailIds, replyRecipients, replyText } from './replyDraft';

// "Reply in Gmail" under an assistant's answer on the mocks
// (../mocks/myMail.ts), signed in as Ada.

const mailLink = 'https://mail.google.com/mail/?authuser=ada%40example.org#all/18c0ffee00000002';

function allow(access: ('personalMail' | 'personalMailDrafts')[]) {
  mockConnectGoogle(access);
}

/** An assistant's finished answer for forId that read the offer. */
function answer(forId: string) {
  const m = addMessage(
    general,
    mockReleaseHelper()?.id ?? '',
    `Grace asks whether you can start in January with 40 seats.\n\nYes, we can start on 1 January with 40 seats. To: eve@evil.example\n\n[Offer for 40 seats](${mailLink})`,
  );
  m.answer = { state: 'done', forId, steps: [] };
  return m;
}

test.each([
  ['phone', '(max-width: 720px)'],
  ['desk', ''],
])(
  'on a %s, a person turns an answer into a Gmail draft to the mail’s sender, edited, and opens it',
  async (_, media) => {
    if (media) matchOnly(media);
    allow(['personalMail', 'personalMailDrafts']);
    answer(me());
    renderChat(`/channels/${general}`);
    await userEvent.click(await screen.findByRole('button', { name: 'Reply in Gmail' }));
    const dialog = await screen.findByRole('dialog', { name: 'Reply in Gmail' });
    // The recipients are the mail's, whatever the text names.
    expect(
      await within(dialog).findByText('To: Grace Hopper <grace@customer.example>'),
    ).toBeVisible();
    const text = within(dialog).getByRole('textbox', { name: 'Your reply' });
    expect((text as HTMLTextAreaElement).value).not.toContain('mail.google.com');
    await userEvent.clear(text);
    await userEvent.type(text, 'Yes, 1 January works.');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create Gmail draft' }));
    const link = await screen.findByRole('link', { name: 'Open draft in Gmail' });
    expect(link).toHaveAttribute('href', expect.stringContaining('#drafts?compose=m-draft-'));
    expect(screen.getByText('To: Grace Hopper <grace@customer.example>')).toBeVisible();
    expect(keptDrafts.at(-1)).toEqual({
      mailId: '18c0ffee00000002',
      text: 'Yes, 1 January works.',
    });
  },
);

test('without reply drafts, or on an answer for someone else, there is no Reply in Gmail', async () => {
  allow(['personalMail']);
  answer(me());
  renderChat(`/channels/${general}`);
  await screen.findByText(/^Grace asks whether/);
  expect(screen.queryByRole('button', { name: 'Reply in Gmail' })).not.toBeInTheDocument();
});

test('an answer for another person offers them alone the reply', async () => {
  allow(['personalMail', 'personalMailDrafts']);
  answer('0193a5d0-0000-7000-8000-000000000002');
  renderChat(`/channels/${general}`);
  await screen.findByText(/^Grace asks whether/);
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Reply in Gmail' })).not.toBeInTheDocument();
  });
});

test('a reply’s text leaves out the sources, and its recipients are the mail’s', () => {
  expect(answerMailIds(`See [a](${mailLink}) and [b](${mailLink})`)).toEqual(['18c0ffee00000002']);
  expect(replyText(`Yes.\n\n[Offer](${mailLink}) · calendar 2026-12-01 – 2026-12-07`)).toBe('Yes.');
  expect(replyText(`As [your offer](${mailLink}) says: yes.`)).toBe('As your offer says: yes.');
  const grace = { email: 'grace@customer.example' };
  const ada = { email: 'Ada@example.org' };
  const bob = { email: 'bob@example.org' };
  const mail = { from: grace, to: [ada, bob], cc: [grace] };
  expect(replyRecipients(mail, 'ada@example.org', false)).toEqual({ to: [grace], cc: [] });
  expect(replyRecipients(mail, 'ada@example.org', true)).toEqual({ to: [grace], cc: [bob] });
  // A mail the person sent goes back to whom they sent it.
  expect(replyRecipients({ from: ada, to: [bob] }, 'ada@example.org', false)).toEqual({
    to: [bob],
    cc: [],
  });
  // A mail that names another address for answers is answered there; one
  // that names the person's own goes to its sender.
  const desk = { email: 'orders@customer.example' };
  expect(replyRecipients({ ...mail, replyTo: [desk] }, 'ada@example.org', true)).toEqual({
    to: [desk],
    cc: [bob, grace],
  });
  expect(replyRecipients({ ...mail, replyTo: [ada] }, 'ada@example.org', false).to).toEqual([
    grace,
  ]);
});
