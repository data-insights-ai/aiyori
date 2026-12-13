// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';

import { showBootFailure } from './bootFailure';

test('a page that could not start says so in the browser’s language and offers to try again', () => {
  const root = document.createElement('div');
  document.body.append(root);
  showBootFailure(root, ['de-AT', 'en']);
  expect(screen.getByRole('heading', { name: 'Aiyori konnte nicht starten' })).toBeVisible();
  expect(screen.getByRole('button', { name: 'Erneut versuchen' })).toBeVisible();
  root.remove();
  document.documentElement.lang = 'en';
});
