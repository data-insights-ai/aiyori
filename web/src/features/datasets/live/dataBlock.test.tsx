// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { scrollToEnds } from '../../../test/intersection';
import { mockContentOf, mockDocument } from '../../documents/mocks/documents';
import { mockEdit } from '../../documents/mocks/edits';
import { documentPage, seenBlock } from '../../documents/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { general, renderChat } from '../../chat/testing';
import { WaitingForYou } from '../../notify/inbox/WaitingForYou';
import { preloadSlots } from '../../slots';
import { changed, mockDataSet } from '../mocks/state';
import { isDataParams } from './params';

beforeAll(preloadSlots);

const bob = () => mockAccounts()[1]?.id ?? '';
const columns = [
  { name: 'day', type: 'time' as const },
  { name: 'open', type: 'number' as const },
];

async function opened(...params: object[]) {
  const document = mockDocument(general, 'Plan', bob(), {
    type: 'doc',
    content: [
      { type: 'paragraph' },
      ...params.map((p) => ({ type: 'liveBlock', attrs: { kind: 'data', params: p } })),
    ],
  });
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await screen.findByRole('textbox', { name: 'Text of Plan' });
  // Each loads once it comes into view.
  if (params.length > 0) await screen.findAllByRole('region', { name: 'Data set' });
  scrollToEnds();
  return document;
}

/** Someone lets Bob alone read a data set the reader has seen. */
function restrict(kept: ReturnType<typeof mockDataSet>) {
  kept.dataSet = {
    ...kept.dataSet,
    createdBy: bob(),
    audience: 'chosen',
    readers: { people: [bob()], groups: [] },
  };
  changed(kept.dataSet);
}

test('a data set goes into a document, which keeps its id and how it shows alone', async () => {
  const { dataSet } = mockDataSet(general, { name: 'Tickets', columns }, [{ open: 7411 }]);
  const document = await opened();
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Data set' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Data set' }));
  await dialog.findByRole('option', { name: 'Tickets' });
  await userEvent.selectOptions(dialog.getByRole('combobox', { name: /^Data set/ }), 'Tickets');
  await userEvent.click(await dialog.findByRole('checkbox', { name: 'open' }));
  await userEvent.click(dialog.getByRole('button', { name: 'Insert' }));
  expect(
    await (await seenBlock('Data set')).findByRole('cell', { name: '7,411' }),
  ).toBeInTheDocument();
  const params = { dataSetId: dataSet.id, as: 'table', columns: ['open'] };
  await waitFor(() => {
    expect(JSON.stringify(mockContentOf(document.id))).toContain(JSON.stringify(params));
  });
  expect(JSON.stringify(mockContentOf(document.id))).not.toMatch(/7411|Tickets/);
});

test('a block shows who is not among the chosen readers neither name nor row', async () => {
  const { dataSet } = mockDataSet(
    general,
    {
      name: 'Salaries',
      columns,
      createdBy: bob(),
      audience: 'chosen',
      readers: { people: [bob()], groups: [] },
    },
    [{ open: 7411 }],
  );
  await opened({ dataSetId: dataSet.id, as: 'number' });
  expect(await screen.findByText('This data is restricted to others.')).toBeInTheDocument();
  expect(document.body).not.toHaveTextContent(/Salaries|7,?411/);
  expect(screen.getByRole('region', { name: 'Data set' })).toBeInTheDocument();
});

test('a block is titled after its data set, and after the column where it shows one', async () => {
  const kept = mockDataSet(
    general,
    { name: 'Tickets', columns: [...columns, { name: 'closed', type: 'number' }] },
    [{ day: '2026-12-01', open: 7411, closed: 3 }],
  );
  const { id: dataSetId } = kept.dataSet;
  await opened({ dataSetId, as: 'table' }, { dataSetId, as: 'number' });
  expect(await screen.findByRole('region', { name: 'Tickets' })).toBeInTheDocument();
  expect(await screen.findByRole('region', { name: 'Tickets: open' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Remove Tickets: open' })).toBeInTheDocument();
  // Once restricted to others, the reader no longer knows the name.
  restrict(kept);
  await waitFor(() => {
    expect(screen.getAllByRole('region', { name: 'Data set' })).toHaveLength(2);
  });
  expect(document.body).not.toHaveTextContent('Tickets');
});

test('a suggested block in Waiting for you loses name and rows once they are restricted', async () => {
  const kept = mockDataSet(general, { name: 'Salaries', columns }, [{ open: 7411 }]);
  const plan = mockDocument(general, 'Plan', bob());
  const live = `[listDataSetRows](<aiyori:live/data?as=table&dataSetId=${kept.dataSet.id}>)`;
  await mockEdit(plan.id, bob(), live, { suggested: true });
  // The layout alone shows: no page of the conversation follows its changes.
  renderChat(`/channels/${general}`, undefined, () => <WaitingForYou />);
  await screen.findByRole('region', { name: 'Suggested change in “Plan”' });
  scrollToEnds();
  expect(await screen.findByRole('cell', { name: '7,411' })).toBeInTheDocument();
  restrict(kept);
  expect(await screen.findByText('This data is restricted to others.')).toBeInTheDocument();
  expect(document.body).not.toHaveTextContent(/Salaries|7,?411/);
});

test('the dialog runs a chart along the first time column', async () => {
  const { dataSet } = mockDataSet(general, { name: 'Tickets', columns }, []);
  await opened({ dataSetId: dataSet.id, as: 'line' });
  await userEvent.click(await screen.findByRole('button', { name: 'Change Tickets: open' }));
  const axis = await screen.findByRole('combobox', { name: 'Along the axis' });
  expect(axis).toHaveValue('day');
  expect(within(axis).queryByRole('option', { name: 'When the row was written' })).toBeNull();
});

test('a block takes only what the server takes', () => {
  const dataSetId = '01890000-0000-7000-8000-000000000001';
  expect(isDataParams({ dataSetId, as: 'line', columns: ['open'], axis: 'day' })).toBe(true);
  for (const bad of [
    { as: 'table' },
    { dataSetId: 'x', as: 'table' },
    { dataSetId, as: 'pie' },
    { dataSetId, as: 'table', columns: 'open' },
    { dataSetId, as: 'table', columns: ['a b'] },
    { dataSetId, as: 'table', rows: [] },
  ])
    expect(isDataParams(bad)).toBe(false);
});
