// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { ConfirmCall } from './ConfirmCall';
import type { AssistantConfirmation, Decision } from './hookQueries';

const reading: AssistantConfirmation = {
  id: '01900000-0000-7000-8000-000000000001',
  assistantId: '01900000-0000-7000-8000-000000000002',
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
  server.use(
    http.get('/assistant-confirmations', ({ response }) =>
      response(200).json({ items: [reading] }),
    ),
    http.put(
      '/assistant-confirmations/{confirmationId}/decision',
      async ({ request, response }) => {
        const body = await request.json();
        decided.push(body);
        return response(200).json({
          ...reading,
          state: 'confirmed',
          readGranted: body.readChannel === true,
        });
      },
    ),
  );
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
  server.use(
    http.get('/assistant-confirmations', ({ response }) =>
      response(200).json({ items: [command, page] }),
    ),
  );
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
  server.use(
    http.get('/assistant-confirmations', ({ response }) =>
      response(200).json({ items: [offline] }),
    ),
  );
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
  server.use(
    http.get('/assistant-confirmations', ({ response }) =>
      response(200).json({ items: [sending] }),
    ),
  );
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
  server.use(
    http.get('/assistant-confirmations', ({ response }) =>
      response(200).json({ items: [confirmation] }),
    ),
    http.put(
      '/assistant-confirmations/{confirmationId}/decision',
      async ({ request, response }) => {
        decided.push(await request.json());
        return response(200).json({ ...confirmation, state: 'confirmed' });
      },
    ),
  );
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
    expect(decided).toEqual([{ confirm: false, callHash: 'a'.repeat(64) }]);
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
