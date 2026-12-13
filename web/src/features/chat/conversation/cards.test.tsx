// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';

import { engineering, renderChat } from '../testing';

// The deploy bot's message carries a webhook's card (chatSeedExtras.ts).
test("a webhook's card shows its linked title, text, fields and footer", async () => {
  renderChat(`/channels/${engineering}`);
  const title = await screen.findByRole('link', { name: 'Pipeline 1287' });
  expect(title).toHaveAttribute('href', 'https://ci.example.org/pipelines/1287');
  expect(title).toHaveAttribute('target', '_blank');
  const card = title.closest('.msg-card');
  if (!(card instanceof HTMLElement)) throw new Error('no card');
  expect(card).toHaveAttribute('data-tone', 'good');
  // The tone is said in words, not by the bar's colour alone.
  expect(within(card).getByText('Success:')).toHaveClass('sr-only');
  expect(within(card).getByText('42').tagName).toBe('STRONG');
  const fields = within(card).getAllByRole('term');
  expect(fields.map((f) => f.textContent)).toEqual(['Branch', 'Duration']);
  expect(within(card).getByText('CI')).toBeInTheDocument();
});
