// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { openDetails, send } from './chat';
import { openConversation, openDirect, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

/** Turns on mention without membership for the workspace, as an admin. */
async function allowAgents(page: import('@playwright/test').Page) {
  await openTab(page, 'Administration', 'Agents');
  const toggle = page.getByRole('switch', {
    name: /People may ask agents where they are no member/,
  });
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-checked', 'true');
  await expectAccessible(page);
}

test('a member asks an outside agent that is no member, after the notice of its host', async ({
  page,
}) => {
  await join(page, 'Ada');
  await allowAgents(page);
  await openConversation(page, /^engineering/);
  const composer = page.getByRole('textbox', { name: 'Message #engineering' });
  await composer.pressSequentially('Please check @Rese');
  const list = page.getByRole('listbox', { name: 'People to mention' });
  await list.getByRole('option', { name: /Research agent/ }).click();
  await composer.pressSequentially(' the release notes');
  // The first call names the host the agent sends to; the message waits.
  const notice = page
    .getByRole('status')
    .filter({ hasText: /Research agent sends what it reads to/ });
  await expect(notice).toBeVisible();
  await expectAccessible(page);
  await notice
    .getByRole('button', { name: 'Understood: Research agent sends to another host' })
    .click();
  await expect(notice).toBeHidden();
  await send(page, composer);
  const feed = page.getByRole('feed', { name: 'Messages' });
  await expect(feed.getByText(/the release notes/).last()).toBeVisible();
});

test('everyone in a direct conversation says yes to an outside agent, and withdraws', async ({
  page,
}) => {
  await join(page, 'Ada');
  await allowAgents(page);
  await openDirect(page, 'bob', /^Bob(?![’'])/);
  await openDetails(page, 'Agents');
  const agent = page.getByRole('combobox', { name: 'Say yes to an outside agent' });
  await agent.fill('Rese');
  await expect(page.getByRole('option', { name: /Research agent/ })).toBeVisible();
  await agent.press('Enter');
  // The picker takes several agents and stays open; Escape closes its list.
  await agent.press('Escape');
  await page.getByRole('button', { name: 'Say yes' }).click();
  const yeses = page.getByRole('list', { name: 'Who said yes' });
  await expect(yeses.getByText(/Yes: Ada · Not yet: Bob/)).toBeVisible();
  await expectAccessible(page);
  await yeses.getByRole('button', { name: 'Withdraw your yes to Research agent' }).click();
  await expect(yeses).toBeHidden();
});
