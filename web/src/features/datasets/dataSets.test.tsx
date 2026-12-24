// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitForElementToBeRemoved, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { useState } from 'react';

import { mockRealtime } from '../../mocks/realtime';
import { mockAccounts, resetIdentityMock } from '../identity/mocks/identity';
import { channelDetailsPage, general, renderChat, renderPage } from '../chat/testing';
import { WaitingForYou } from '../notify/inbox/WaitingForYou';
import { preloadSlots } from '../slots';
import { mockDataSet, state, type Waiting, write } from './mocks/state';
import { DataSetPolicy } from './policy/DataSetPolicy';
import { DataSetView } from './view';

beforeAll(preloadSlots);

const bob = () => mockAccounts()[1]?.id ?? '';
const numbers = [{ name: 'open', type: 'number' as const }];
const calendar = {
  audience: 'own' as const,
  createdBy: bob(),
  source: { tool: 'google_calendar_list_events', arguments: { from: 'today' } },
};
const firstWrite = (dataSetId: string, rows: Waiting['rows']): Waiting => ({
  id: crypto.randomUUID(),
  dataSetId,
  workflowId: crypto.randomUUID(),
  by: bob(),
  rows,
  createdAt: '2026-12-24T08:00:00Z',
});
const page = `/channels/${general}/details/data-sets`;

test('a data set is created with its columns and says who will see it', async () => {
  renderChat(page, [channelDetailsPage]);
  await userEvent.click(await screen.findByRole('button', { name: 'New data set' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'New data set' }));
  expect(
    dialog.getByText(/shared with everyone who reads the channel, although it was read with/),
  ).toBeInTheDocument();
  await userEvent.type(dialog.getByRole('textbox', { name: 'Name' }), 'Tickets');
  expect(dialog.getByRole('button', { name: 'Create' })).toBeDisabled();
  await userEvent.type(dialog.getByRole('textbox', { name: 'Name of column 1' }), 'open');
  await userEvent.selectOptions(
    dialog.getByRole('combobox', { name: 'Type of column 1' }),
    'Number',
  );
  await userEvent.click(dialog.getByRole('button', { name: 'Create' }));
  await userEvent.click(await screen.findByRole('button', { name: /Tickets/ }));
  expect(await screen.findByText('No data yet.')).toBeInTheDocument();
  expect(await screen.findByText(/^Everyone who reads #general sees/)).toBeInTheDocument();
  expect(state.kept[0]?.dataSet).toMatchObject({ audience: 'channel', columns: numbers });
});

test('who is not among the chosen readers gets neither its name nor its rows', async () => {
  const kept = mockDataSet(
    general,
    {
      name: 'Salaries',
      columns: numbers,
      createdBy: bob(),
      audience: 'chosen',
      readers: { people: [bob()], groups: [] },
    },
    [{ open: 7411 }],
  );
  renderPage(() => <DataSetView dataSetId={kept.dataSet.id} />);
  expect(await screen.findByText('This data is restricted to others.')).toBeInTheDocument();
  expect(document.body).not.toHaveTextContent(/Salaries|7411/);
});

test('who comes back sees what was written meanwhile', async () => {
  const kept = mockDataSet(general, { name: 'Tickets', columns: numbers }, [{ open: 7411 }]);
  renderPage(function Page() {
    const [shown, setShown] = useState(true);
    return (
      <>
        <button
          type="button"
          onClick={() => {
            setShown(!shown);
          }}
        >
          Go
        </button>
        {shown && <DataSetView dataSetId={kept.dataSet.id} />}
      </>
    );
  });
  expect(await screen.findByRole('cell', { name: '7,411' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Go' }));
  // Nobody follows the conversation now, so nobody hears of it.
  write(kept, [{ open: 7412 }]);
  await userEvent.click(screen.getByRole('button', { name: 'Go' }));
  expect(await screen.findByRole('cell', { name: '7,412' })).toBeInTheDocument();
});

test('the readers changed away from someone take the rows off their screen', async () => {
  const kept = mockDataSet(general, { name: 'Pay', columns: numbers, createdBy: bob() }, [
    { open: 7411 },
  ]);
  renderPage(() => <DataSetView dataSetId={kept.dataSet.id} />);
  expect(await screen.findByRole('cell', { name: '7,411' })).toBeInTheDocument();
  kept.dataSet = { ...kept.dataSet, audience: 'chosen', readers: { people: [bob()], groups: [] } };
  const { changed } = await import('./mocks/state');
  act(() => {
    changed(kept.dataSet);
  });
  expect(await screen.findByText('This data is restricted to others.')).toBeInTheDocument();
  expect(document.body).not.toHaveTextContent('7,411');
});

test('a number shows its trend and follows what is written', async () => {
  const kept = mockDataSet(general, { name: 'Tickets', columns: numbers }, [
    { open: 10 },
    { open: 12 },
  ]);
  renderPage(() => <DataSetView dataSetId={kept.dataSet.id} shown={{ as: 'number' }} />);
  expect(await screen.findByText('Up 2')).toBeInTheDocument();
  expect(screen.getByRole('img', { name: 'The last 2 values, from 10 to 12' })).toBeInTheDocument();
  expect(screen.getByText(/^Last written/)).toBeInTheDocument();
  act(() => {
    write(kept, [{ open: 5 }]);
  });
  expect(await screen.findByText('Down 7')).toBeInTheDocument();
});

test('a chart has its rows as a table, with the columns it has no line for', async () => {
  const names = ['a', 'b', 'c', 'd', 'e'];
  const kept = mockDataSet(
    general,
    {
      name: 'Queues',
      columns: [
        { name: 'day', type: 'time' },
        ...names.map((name) => ({ name, type: 'number' as const })),
      ],
    },
    [{ day: '2026-12-23', a: 1, b: 2, c: 3, d: 4, e: 55 }],
  );
  renderPage(() => <DataSetView dataSetId={kept.dataSet.id} shown={{ as: 'line', axis: 'day' }} />);
  expect(await screen.findByText('1 more column is only in the table.')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Show as a table' }));
  const table = within(screen.getByRole('table', { name: 'Queues' }));
  expect(table.getByRole('cell', { name: '12/23/26' })).toBeInTheDocument();
  expect(table.getByRole('cell', { name: '55' })).toBeInTheDocument();
});

test('texts with a T that are no dates are drawn along the axis and in the table', async () => {
  const kept = mockDataSet(
    general,
    { name: 'Teams', columns: [{ name: 'team', type: 'text' }, ...numbers] },
    [
      { team: 'Total', open: 7411 },
      { team: 'Test', open: 7412 },
    ],
  );
  renderPage(() => (
    <DataSetView dataSetId={kept.dataSet.id} shown={{ as: 'line', axis: 'team' }} />
  ));
  await userEvent.click(await screen.findByRole('button', { name: 'Show as a table' }));
  const table = within(screen.getByRole('table', { name: 'Teams' }));
  expect(table.getByRole('cell', { name: 'Total' })).toBeInTheDocument();
  expect(table.getByRole('cell', { name: 'Test' })).toBeInTheDocument();
});

test('a failed update says when and why beside the data there is', async () => {
  const kept = mockDataSet(general, { name: 'Tickets', columns: numbers }, [{ open: 3 }]);
  kept.dataSet.failure = { at: '2026-12-24T08:00:00Z', reason: 'detached' };
  renderPage(() => <DataSetView dataSetId={kept.dataSet.id} />);
  expect(await screen.findByRole('cell', { name: '3' })).toBeInTheDocument();
  expect(screen.getByText(/failed: the workflow’s owner has not agreed/)).toBeInTheDocument();
});

test('a cell is shown as the text it is', async () => {
  const kept = mockDataSet(general, { name: 'Notes', columns: [{ name: 'note', type: 'text' }] }, [
    { note: '[go](https://example.org) <b>@bob</b>' },
  ]);
  renderPage(() => <DataSetView dataSetId={kept.dataSet.id} />);
  expect(
    await screen.findByRole('cell', { name: '[go](https://example.org) <b>@bob</b>' }),
  ).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: /go/ })).not.toBeInTheDocument();
});

test('nothing is called with a reader’s connection before they agreed', async () => {
  state.policy.tools = [calendar.source.tool];
  const kept = mockDataSet(general, {
    name: 'My day',
    columns: [{ name: 'title', type: 'text' }],
    ...calendar,
  });
  const asked: string[] = [];
  const { server } = await import('../../mocks/server');
  server.events.on('request:start', ({ request }) => {
    if (request.url.includes('/rows')) asked.push(request.url);
  });
  renderPage(() => <DataSetView dataSetId={kept.dataSet.id} />);
  const agree = await screen.findByRole('button', { name: 'Agree and show' });
  expect(screen.getByText(/google_calendar_list_events/)).toBeInTheDocument();
  expect(asked).toEqual([]);
  await userEvent.click(agree);
  expect(await screen.findByRole('cell', { name: 'Design review' })).toBeInTheDocument();
  expect(asked).toHaveLength(1);
});

test('widening warns, and says whose workflow stops filling it', async () => {
  const kept = mockDataSet(
    general,
    {
      name: 'Revenue',
      columns: numbers,
      audience: 'chosen',
      readers: { people: [mockAccounts()[0]?.id ?? ''], groups: [] },
      workflows: [
        { workflowId: crypto.randomUUID(), attached: true, ownerId: bob(), name: 'Every hour' },
      ],
    },
    [{ open: 1 }],
  );
  write(kept, [{ open: 2 }], bob());
  renderChat(page, [channelDetailsPage]);
  await userEvent.click(await screen.findByRole('button', { name: /Revenue/ }));
  expect(
    await screen.findByText(/^1 workflow fills it with the rights of Bob/),
  ).toBeInTheDocument();
  await userEvent.click(await screen.findByRole('button', { name: 'Edit' }));
  await userEvent.click(await screen.findByRole('radio', { name: /^Everyone in the channel/ }));
  expect(screen.getByText(/keeps only the rows written with your rights/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(
    await screen.findByText('The workflow “Every hour” no longer fills it'),
  ).toBeInTheDocument();
  expect(screen.getByText(/^Its owner Bob has to agree/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Agree' })).not.toBeInTheDocument();
  expect(kept.rows.map((r) => r.cells)).toEqual([{ open: 1 }]);
});

test('a detached workflow’s owner agrees to the readers', async () => {
  const ada = mockAccounts()[0]?.id ?? '';
  mockDataSet(general, {
    name: 'Revenue',
    columns: numbers,
    workflows: [
      { workflowId: crypto.randomUUID(), attached: false, ownerId: ada },
      { workflowId: crypto.randomUUID(), attached: false },
    ],
  });
  renderChat(page, [channelDetailsPage]);
  await userEvent.click(await screen.findByRole('button', { name: /Revenue/ }));
  expect(await screen.findByText(/^It waits until you agree/)).toBeInTheDocument();
  // One whose owner nobody knows waits for no one here.
  expect(screen.getByText(/^Its owner has to agree/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Agree' }));
  expect(
    await screen.findByText(/^1 workflow fills it with the rights of Ada Admin,/),
  ).toBeInTheDocument();
});

test('a workflow’s first write waits for a person, who sees every row', async () => {
  const kept = mockDataSet(general, { name: 'Tickets', columns: numbers });
  state.waiting = [
    firstWrite(
      kept.dataSet.id,
      Array.from({ length: 11 }, (_, i) => ({ open: 100 + i })),
    ),
  ];
  renderPage(() => <WaitingForYou />);
  const item = within(
    await screen.findByRole('region', { name: 'A workflow wants to write into “Tickets”' }),
  );
  expect(item.getByRole('cell', { name: '100' })).toBeInTheDocument();
  expect(item.queryByRole('cell', { name: '110' })).not.toBeInTheDocument();
  await userEvent.click(item.getByRole('button', { name: 'Show all 11 rows' }));
  expect(await item.findByRole('cell', { name: '110' })).toBeInTheDocument();
  await userEvent.click(item.getByRole('button', { name: 'Accept' }));
  await vi.waitFor(() => {
    expect(kept.rows).toHaveLength(11);
  });
});

// In a conversation of any size, though only the channel's topic says so.
test('a first write another person decided leaves the list', async () => {
  const kept = mockDataSet(general, { name: 'Tickets', columns: numbers });
  state.waiting = [firstWrite(kept.dataSet.id, [{ open: 1 }])];
  renderPage(() => <WaitingForYou />);
  const name = 'A workflow wants to write into “Tickets”';
  await screen.findByRole('region', { name });
  state.waiting = [];
  act(() => {
    mockRealtime.emit(`channel:${general}`, { type: 'proposals.changed', channelId: general });
  });
  await waitForElementToBeRemoved(screen.queryByRole('region', { name }));
});

// Nobody is told in a large conversation, so opening the list asks anew.
test('a first write nobody was told of is there when the list opens again', async () => {
  const kept = mockDataSet(general, { name: 'Tickets', columns: numbers });
  renderPage(() => {
    const [open, setOpen] = useState(true);
    return (
      <>
        <button
          onClick={() => {
            setOpen(!open);
          }}
        >
          Activity
        </button>
        {open && <WaitingForYou />}
      </>
    );
  });
  const activity = await screen.findByRole('button', { name: 'Activity' });
  await screen.findByRole('region', { name: /^Waiting for you/ });
  await userEvent.click(activity);
  state.waiting = [firstWrite(kept.dataSet.id, [{ open: 1 }])];
  await userEvent.click(activity);
  expect(
    await screen.findByRole('region', { name: 'A workflow wants to write into “Tickets”' }),
  ).toBeInTheDocument();
});

test('the policy keeps to the ceilings and releases tools', async () => {
  resetIdentityMock(true);
  renderPage(DataSetPolicy);
  await userEvent.click(await screen.findByRole('button', { name: /^Edit/ }));
  const rows = screen.getByRole('spinbutton', { name: 'Rows per data set' });
  await userEvent.clear(rows);
  await userEvent.type(rows, '9999999');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(rows).toBeInvalid();
  await userEvent.clear(rows);
  await userEvent.type(rows, '500');
  await userEvent.click(await screen.findByRole('checkbox', { name: /google_calendar_list/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('button', { name: /^Edit/ })).toBeInTheDocument();
  expect(state.policy).toMatchObject({ limits: { rows: 500 }, tools: [calendar.source.tool] });
});
