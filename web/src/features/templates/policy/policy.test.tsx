// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { renderPage } from '../../chat/testing';
import { resetWrittenMock, setTemplatePolicyMock, templateMock } from '../mocks/written';
import { TemplatePolicy } from './TemplatePolicy';

// Administration → AI → Templates on the mocks, signed in as Ada.

beforeEach(resetWrittenMock);

const edit = async () => {
  renderPage(TemplatePolicy);
  await userEvent.click(await screen.findByRole('button', { name: /^Edit/ }));
};

test('an admin says who writes, what is offered and the limits', async () => {
  await edit();
  await userEvent.click(screen.getByRole('checkbox', { name: 'Daily standup' }));
  const person = screen.getByRole('spinbutton', { name: /Templates per person/ });
  await userEvent.clear(person);
  await userEvent.type(person, '900');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  // Past what the policy may allow: nothing is sent.
  expect(templateMock('daily-standup')).toBeDefined();
  await userEvent.clear(person);
  await userEvent.type(person, '5');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText('Not offered')).toBeInTheDocument();
  expect(screen.getByText('5')).toBeInTheDocument();
  expect(templateMock('daily-standup')).toBeUndefined();
});

test('a policy another admin changed meanwhile is a conflict', async () => {
  await edit();
  setTemplatePolicyMock({ apply: 'admins' });
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(
    await screen.findByText('Another admin changed the policy meanwhile.'),
  ).toBeInTheDocument();
});
