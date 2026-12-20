// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { askInThread, renderPage } from '../../chat/testing';
import { mockMail, mockTrusted, setMockAnswerPace } from '../mocks/answers';
import { mockReleaseHelper } from '../mocks/assistants';
import { MyAgentRulesPage } from '../agentrules';
import { RuleReceipts } from './RuleReceipts';

const helper = () => mockReleaseHelper()?.id ?? '';

beforeEach(() => {
  setMockAnswerPace(0, 2);
});

test('a mail a rule let run shows a receipt whose rule the person revokes', async () => {
  const thread = await askInThread(`<@${helper()}> mail Ann ${mockTrusted}`);
  const receipts = await thread.findByRole('list', { name: 'Done without asking' });
  expect(
    within(receipts).getByText(/Ran without asking: Send mail to ann@example.com/),
  ).toBeInTheDocument();
  await userEvent.click(await within(receipts).findByRole('button', { name: 'Revoke rule' }));
  await screen.findByText(/Ran without asking/);
  expect(thread.queryByRole('button', { name: 'Revoke rule' })).not.toBeInTheDocument();
});

test("a yes for always keeps the rule in the person's rules", async () => {
  const thread = await askInThread(`<@${helper()}> mail the numbers ${mockMail}`);
  const asking = await thread.findByRole('group', { name: /wants to send this mail/ });
  await userEvent.click(
    within(asking).getByRole('radio', {
      name: 'Always allow for ann@example.com, eve@partner.example',
    }),
  );
  await userEvent.click(within(asking).getByRole('button', { name: 'Confirm' }));
  await thread.findByText(/I will react/);
  renderPage(MyAgentRulesPage);
  expect(await screen.findByText('For named recipients and sites')).toBeInTheDocument();
  expect(screen.getByText('mail:ann@example.com, mail:eve@partner.example')).toBeInTheDocument();
});

test('another member reads only that a rule allowed a call', async () => {
  renderPage(() => (
    <RuleReceipts
      message={{
        answer: { steps: [{ at: '2026-12-04T09:00:00Z', tool: 'my_mail_send', ruled: true }] },
      }}
    />
  ));
  expect(await screen.findByText('Ran without asking: Send mail.')).toBeInTheDocument();
  expect(screen.queryByText(/@/)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Revoke rule' })).not.toBeInTheDocument();
});
