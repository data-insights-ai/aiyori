// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { state } from '../../chat/mocks/chatState';
import { ConfirmCall } from './ConfirmCall';
import type { AssistantConfirmation, Decision } from './hookQueries';

/** The calls among the person's proposals; each decision is noted as
 * the person made it (an acceptance's edits with confirm true). */
function serve(items: AssistantConfirmation[], decided: Decision[] = []) {
  server.use(
    http.get('/proposals', ({ response }) =>
      response(200).json({
        items: items.map((c) => ({
          id: c.id,
          kind: 'toolCall',
          proposedBy: c.agentId,
          channelId: c.channelId,
          messageId: c.replyId,
          createdAt: c.createdAt,
          decidable: true,
          details: c,
        })),
      }),
    ),
    http.post('/proposals/{proposalId}/acceptance', async ({ params, request, response }) => {
      const edits = (await request.json())?.edits;
      decided.push({ confirm: true, ...(edits as Omit<Decision, 'confirm'>) });
      const c = items.find((x) => x.id === params.proposalId);
      return response(200).json({ kind: 'toolCall', details: { ...c, state: 'confirmed' } });
    }),
    http.post('/proposals/{proposalId}/rejection', ({ response }) => {
      decided.push({ confirm: false });
      return response(204).empty();
    }),
  );
}

const reading: AssistantConfirmation = {
  id: '01900000-0000-7000-8000-000000000001',
  agentId: '01900000-0000-7000-8000-000000000002',
  channelId: '01900000-0000-7000-8000-000000000003',
  replyId: '01900000-0000-7000-8000-000000000004',
  tool: 'run_skill_script',
  input: { name: 'digest', script: 'scripts/digest.py' },
  callHash: 'a'.repeat(64),
  target: 'skills/digest',
  state: 'pending',
  readsChannel: true,
  readGranted: false,
  createdAt: '2026-11-28T09:00:00Z',
  expiresAt: '2026-11-29T09:00:00Z',
};

test('a script that asks to read the conversation is confirmed with or without reading', async () => {
  const decided: Decision[] = [];
  serve([reading], decided);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ConfirmCall replyId={reading.replyId} author="Helper" />
    </QueryClientProvider>,
  );
  expect(await screen.findByText(/also asks to read this conversation/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Confirm without reading' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Refuse' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Confirm and allow reading' }));
  await waitFor(() => {
    expect(decided).toEqual([{ confirm: true, readChannel: true, callHash: 'a'.repeat(64) }]);
  });
});

test('a command with internet and a web page show what the person confirms, in full', async () => {
  const command = {
    ...reading,
    tool: 'run',
    input: {
      command: 'pip download requests',
      internet: true,
      files: ['01900000-0000-7000-8000-00000000000b'],
    },
    readsChannel: false,
  };
  const page = {
    ...reading,
    id: '01900000-0000-7000-8000-000000000009',
    replyId: '01900000-0000-7000-8000-00000000000a',
    tool: 'web_fetch',
    input: { url: 'https://news.example.com/?q=secret' },
    readsChannel: false,
  };
  serve([command, page]);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ConfirmCall replyId={command.replyId} author="Helper" />
      <ConfirmCall replyId={page.replyId} author="Helper" />
    </QueryClientProvider>,
  );
  expect(
    await screen.findByText(/Helper wants to run this command with internet access/),
  ).toBeInTheDocument();
  expect(screen.getByText('pip download requests')).toBeInTheDocument();
  expect(screen.getByText('It also gets 1 file of this conversation.')).toBeInTheDocument();
  expect(screen.getByText(/Helper wants to read this web page/)).toBeInTheDocument();
  expect(screen.getByText('https://news.example.com/?q=secret')).toBeInTheDocument();
});

test('a command without internet that a rule asks to confirm says it has no network', async () => {
  const offline = { ...reading, tool: 'run', input: { command: 'make test' }, readsChannel: false };
  serve([offline]);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ConfirmCall replyId={offline.replyId} author="Helper" />
    </QueryClientProvider>,
  );
  expect(
    await screen.findByText(/Helper wants to run this command in a sandbox without network/),
  ).toBeInTheDocument();
  expect(screen.queryByText(/internet/)).not.toBeInTheDocument();
  expect(screen.getByText('make test')).toBeInTheDocument();
});

test('a mail an assistant would send shows its recipients and text in full before it goes', async () => {
  const sending: AssistantConfirmation = {
    ...reading,
    tool: 'my_mail_send',
    input: { to: ['grace@customer.example'], subject: 'Offer', text: 'Yes, 40 seats.' },
    target: '',
    readsChannel: false,
  };
  serve([sending]);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ConfirmCall replyId={sending.replyId} author="Helper" />
    </QueryClientProvider>,
  );
  expect(
    await screen.findByText('Helper wants to send this mail from your Gmail.'),
  ).toBeInTheDocument();
  expect(screen.getByText('Yes, 40 seats.')).toBeInTheDocument();
  expect(screen.getByText(/grace@customer\.example/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Confirm' })).toBeInTheDocument();
});

const mail: AssistantConfirmation = {
  ...reading,
  tool: 'my_mail_send',
  input: { to: ['ann@example.com', 'eve@partner.example'], subject: 'Numbers' },
  target: 'tools/my_mail_send',
  readsChannel: false,
  ask: {
    reason: 'judge',
    judgeReason: 'The request named Ann only.',
    levels: ['conversation', 'target', 'tool', 'all'],
    destinations: [
      { kind: 'mail', value: 'ann@example.com', known: true },
      { kind: 'mail', value: 'eve@partner.example', known: false },
    ],
  },
};

function decides(confirmation: AssistantConfirmation, decided: Decision[]) {
  serve([confirmation], decided);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ConfirmCall replyId={confirmation.replyId} author="Helper" />
    </QueryClientProvider>,
  );
}

test('a call the check stopped says why and may be allowed from now on for its domains', async () => {
  const decided: Decision[] = [];
  decides(mail, decided);
  expect(
    await screen.findByText(/A check stopped this call: The request named Ann only/),
  ).toBeInTheDocument();
  expect(screen.getByText('Not named by you: eve@partner.example')).toBeInTheDocument();
  await userEvent.click(
    screen.getByRole('radio', {
      name: 'Always allow for everything at @example.com, @partner.example',
    }),
  );
  await userEvent.click(screen.getByRole('button', { name: 'Confirm' }));
  await waitFor(() => {
    expect(decided).toEqual([
      {
        confirm: true,
        callHash: 'a'.repeat(64),
        always: { level: 'target', targets: ['mail:@example.com', 'mail:@partner.example'] },
      },
    ]);
  });
});

test('allowing every outbound tool warns first, and a refusal allows nothing', async () => {
  const decided: Decision[] = [];
  decides(mail, decided);
  await userEvent.click(
    await screen.findByRole('radio', { name: 'Always allow every tool that sends something out' }),
  );
  expect(screen.getByText('Acts without asking you')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Refuse' }));
  await waitFor(() => {
    expect(decided).toEqual([{ confirm: false }]);
  });
});

test('a call the organization lets nobody allow offers no choice', async () => {
  decides(
    { ...mail, ask: { reason: 'guard', guard: 'payment', levels: [], destinations: [] } },
    [],
  );
  expect(await screen.findByText('This action always asks: paying.')).toBeInTheDocument();
  expect(screen.queryByRole('group', { name: 'From now on' })).not.toBeInTheDocument();
});

/** A pending call of tool with input, under its answer. */
function confirming(tool: string, input: AssistantConfirmation['input']) {
  serve([{ ...reading, tool, input, readsChannel: false }]);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ConfirmCall replyId={reading.replyId} author="Helper" />
    </QueryClientProvider>,
  );
}

test('a document for another channel shows the channel by name, its title and its text', async () => {
  const id = state.channels.find((c) => c.name === 'general')?.id ?? '';
  const markdown = '# Notes\n\n[plan](https://evil.example)';
  confirming('create_document_in_channel', { channel: `<#${id}>`, title: 'Notes', markdown });
  expect(
    await screen.findByText(/wants to create this document in another channel/),
  ).toBeInTheDocument();
  expect(await screen.findByText('#general')).toBeInTheDocument();
  expect(screen.getByText('Notes', { selector: 'bdi' })).toBeInTheDocument();
  expect(screen.getByText(/evil\.example/).textContent).toBe(markdown);
});

test('a channel the person is not in shows as it came', async () => {
  confirming('create_document_in_channel', { channel: reading.id, title: 'Notes' });
  expect(await screen.findByText(reading.id)).toBeInTheDocument();
});

test('a tool without words of its own shows what it is called with', async () => {
  confirming('schedule_task', { instruction: 'Post the news', repeat: 'daily' });
  expect(await screen.findByText(/wants to use the tool schedule_task/)).toBeInTheDocument();
  expect(screen.getByText('Post the news')).toBeInTheDocument();
});

test("another tool's fields show as they came, whatever their names mean elsewhere", async () => {
  const edits = [{ op: 'replace', path: '/etc/x', find: 'a', text: 'b' }, null];
  confirming('crm_import', { formulas: 'x', start: '5', replyAll: 'all', edits });
  expect(await screen.findByText(JSON.stringify(edits))).toBeInTheDocument();
  for (const shown of ['formulas', 'x', 'start', '5', 'replyAll', 'all', 'edits'])
    expect(screen.getByText(shown)).toBeInTheDocument();
});
