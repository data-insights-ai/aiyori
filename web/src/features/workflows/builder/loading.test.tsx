// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Link } from '@tanstack/react-router';
import { screen } from '@testing-library/react';

import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { general, renderPage } from '../../chat/testing';
import { mockKinds } from '../mocks/validation';
import { Builder } from './Builder';

test('the title and the focus on the link back outlast the loading of the kinds', async () => {
  let release: () => void = () => undefined;
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  server.use(
    http.get('/workflow-kinds', async ({ response }) => {
      await held;
      return response(200).json({ items: mockKinds });
    }),
  );
  renderPage(() => (
    <Builder
      channelId={general}
      back={<Link to="/" />}
      backLabel="Workflows"
      onSaved={() => undefined}
    />
  ));
  const title = await screen.findByRole('heading', { name: 'New workflow', level: 1 });
  const back = screen.getByRole('link', { name: 'Workflows' });
  back.focus();
  expect(screen.queryByRole('heading', { name: 'Then' })).not.toBeInTheDocument();
  release();
  await screen.findByRole('heading', { name: 'Then' });
  expect(title).toBeInTheDocument();
  expect(back).toHaveFocus();
});
