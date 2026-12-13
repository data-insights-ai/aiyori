// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockAnswer, mockLongWork, setMockAnswerPace } from '../../assistant/mocks/answers';
import { mockReleaseHelper } from '../../assistant/mocks/assistants';
import { askInThread } from '../testing';

beforeEach(() => {
  setMockAnswerPace(0, 2);
});

const helper = () => mockReleaseHelper()?.id ?? '';

const ask = askInThread;

test('long work shows its steps, asks a question in the thread and goes on with the answer', async () => {
  const thread = await ask(`<@${helper()}> convert the report ${mockLongWork}`);
  const question = await thread.findByRole('form', { name: 'Release Helper asks you:' });
  expect(
    within(question).getByText('Should the report be a PDF or a Word file?'),
  ).toBeInTheDocument();
  expect(
    thread.getByText('Release Helper is waiting for the person who asked'),
  ).toBeInTheDocument();
  expect(thread.getAllByText('Asked a question')).toHaveLength(2);
  await userEvent.type(within(question).getByLabelText('Your answer'), 'PDF');
  await userEvent.click(within(question).getByRole('button', { name: 'Send answer' }));
  expect(await thread.findByText(mockAnswer.split('\n').at(-1) ?? '')).toBeInTheDocument();
  expect(thread.queryByRole('form', { name: 'Release Helper asks you:' })).toBeNull();
  // The last step and the close may arrive after the text.
  const steps = await thread.findByText(/^4 steps · took \d+:\d\d$/);
  await userEvent.click(steps);
  expect(thread.getByText('Converting the report')).toBeVisible();
  expect(thread.getByText('Ran a script')).toBeVisible();
});

test('the person who asked cancels an answer that is still going', async () => {
  setMockAnswerPace(60_000);
  const thread = await ask(`<@${helper()}> convert the report`);
  const cancel = await thread.findByRole('button', { name: 'Cancel' });
  expect(thread.getByRole('button', { name: 'Take over' })).toBeInTheDocument();
  await userEvent.click(cancel);
  expect(await thread.findByText(/canceled Release Helper's work\.$/)).toBeInTheDocument();
  expect(thread.queryByRole('button', { name: 'Cancel' })).toBeNull();
});

test('taking over a waiting answer ends its question and hands the work to the person', async () => {
  const thread = await ask(`<@${helper()}> convert the report ${mockLongWork}`);
  await thread.findByRole('form', { name: 'Release Helper asks you:' });
  await userEvent.click(thread.getByRole('button', { name: 'Take over' }));
  expect(
    await thread.findByText(
      /took over from Release Helper\. The steps, text and files so far stay here\.$/,
    ),
  ).toBeInTheDocument();
  expect(thread.queryByRole('form', { name: 'Release Helper asks you:' })).toBeNull();
  expect(await thread.findByText(/^2 steps · took/)).toBeInTheDocument();
});
