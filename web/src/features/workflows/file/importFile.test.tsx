// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Link } from '@tanstack/react-router';

import { general, renderPage } from '../../chat/testing';
import { Builder } from '../builder';

const upload = async (timeZone: string, steps: unknown[]) => {
  const text = JSON.stringify({
    name: 'From a file',
    definition: { trigger: { kind: 'schedule', timeZone }, steps },
  });
  await userEvent.upload(
    await screen.findByLabelText('Import a file', { selector: 'input' }),
    new File([text], 'x.json', { type: 'application/json' }),
  );
};

test('a file read over a draft shows its own values, and that saving confirms its calls', async () => {
  renderPage(() => (
    <Builder
      channelId={general}
      back={<Link to="/" />}
      backLabel="Home"
      onSaved={() => undefined}
    />
  ));
  await upload('Europe/Vienna', [{ id: 'a', kind: 'post', text: 'Hi' }]);
  const zone = await screen.findByRole('combobox', { name: 'Time zone' });
  await userEvent.clear(zone);
  await userEvent.type(zone, 'Europe/Ber');
  expect(screen.queryByText(/also confirms the calls/)).not.toBeInTheDocument();

  await upload('Asia/Tokyo', [{ id: 'a', kind: 'call', url: 'https://example.com/hook' }]);
  expect(await screen.findByText(/also confirms the calls/)).toBeInTheDocument();
  expect(screen.getByRole('combobox', { name: 'Time zone' })).toHaveValue('Asia/Tokyo');

  // A message's answers go to its URL once confirmed, as a call does.
  await upload('Asia/Tokyo', [{ id: 'a', kind: 'post', text: 'Hi' }]);
  await waitFor(() => {
    expect(screen.queryByText(/also confirms the calls/)).not.toBeInTheDocument();
  });
  await upload('Asia/Tokyo', [{ id: 'a', kind: 'post', actionUrl: 'https://example.com/answers' }]);
  expect(await screen.findByText(/also confirms the calls/)).toBeInTheDocument();
});
