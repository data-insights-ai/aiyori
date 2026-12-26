// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';

import { renderPage } from '../../chat/testing';
import type { Parameter } from '../queries';
import { ParameterFields } from './ParameterFields';
import { initialValues } from './values';

// Every type of parameter gets its control, labelled by the template's
// text; a problem the preview found shows under its field.

const parameters: Parameter[] = [
  { name: 'place', type: 'channel', example: 'Team channel' },
  { name: 'places', type: 'channels', example: ['Team channel'] },
  { name: 'lead', type: 'person', example: 'Team lead' },
  { name: 'team', type: 'people', example: ['Team member'] },
  { name: 'guests', type: 'addresses', example: ['guest@example.com'] },
  { name: 'note', type: 'text', maxLength: 80, example: 'Hello' },
  { name: 'words', type: 'words', example: ['incident'] },
  { name: 'at', type: 'timeOfDay', example: '09:30' },
  { name: 'days', type: 'weekdays', example: ['mon', 'fri'] },
  { name: 'zone', type: 'timeZone', example: 'Europe/Vienna' },
  { name: 'tone', type: 'choice', values: ['short', 'long'], example: 'short' },
];
const labels = Object.fromEntries(parameters.map((p) => [p.name, `Label ${p.name}`]));

test('each parameter type has its control, and a problem shows under its field', async () => {
  const values = initialValues(parameters, 'Europe/Berlin');
  renderPage(() => (
    <ParameterFields
      parameters={parameters}
      labels={labels}
      values={values}
      problems={new Map([['note', ['Needed.']]])}
      onChange={() => {}}
    />
  ));
  // By label, not by role: the time zone's hundreds of options make a
  // query by role slow.
  const field = (name: string) => screen.getByLabelText(new RegExp(`^Label ${name}(?![a-z])`));
  await screen.findByLabelText(/^Label place(?![a-z])/);
  expect(field('places')).toHaveRole('combobox');
  expect(field('lead')).toHaveRole('combobox');
  expect(field('team')).toHaveRole('combobox');
  expect(field('guests')).toBeInTheDocument();
  expect(field('words')).toBeInTheDocument();
  expect(field('days')).toHaveRole('combobox');
  expect(field('note')).toHaveAccessibleDescription('Needed.');
  // Values a person sets once start with the template's example; a place,
  // a person and addresses start empty, the zone is the reader's own.
  expect(field('note')).toHaveValue('Hello');
  expect(field('zone')).toHaveValue('Europe/Berlin');
  expect(field('tone')).toHaveValue('short');
  expect(screen.getByText('Friday')).toBeInTheDocument();
  expect(screen.queryByText('guest@example.com')).not.toBeInTheDocument();
  expect(screen.getAllByText(/^Label at/).length).toBeGreaterThan(0);
});
