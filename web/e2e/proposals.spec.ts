// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Page } from '@playwright/test';

import { expect, test } from './test';
import { expectAccessible, join } from './passkeys';

interface Mocks {
  proposals: {
    addProposal: (p: { accountId: string; channelId: string; markdown: string }) => unknown;
  };
  chat: {
    me: () => string;
    state: { channels: { id: string; name: string }[]; members: Map<string, Set<string>> };
  };
}

// A proposal of Bob's account to Ada in #general, added to the mocks as
// the api would after propose_message
// (src/features/scheduledmessages/mocks/proposals.ts).
async function propose(page: Page, markdown: string) {
  await page.evaluate(async (text) => {
    const load = async <T>(path: string) => (await import(/* @vite-ignore */ path)) as T;
    const { addProposal } = await load<Mocks['proposals']>(
      '/src/features/scheduledmessages/mocks/proposals.ts',
    );
    const { me, state } = await load<Mocks['chat']>('/src/features/chat/mocks/chatState.ts');
    const general = state.channels.find((c) => c.name === 'general');
    const tool = [...(state.members.get(general?.id ?? '') ?? [])].find((id) => id !== me());
    if (!general || !tool) throw new Error('#general has a second member on the mocks');
    addProposal({ accountId: tool, channelId: general.id, markdown: text });
  }, markdown);
}

test('a tool’s proposal: a private preview its owner edits and sends', async ({ page }) => {
  await join(page, 'Ada');
  await propose(
    page,
    'Draft for today:\n\n- **Release** moves to Friday\n- Ada reviews the migration',
  );
  const notice = page.getByRole('region', { name: /proposes a message in #general/ }).first();
  await expect(notice.getByText('Release')).toBeVisible();
  await expectAccessible(page);
  // The page has read the proposals: the next arrives only by its event.
  await propose(page, 'A second one.');
  const second = page.getByRole('region', { name: /proposes a message in #general/ }).nth(1);
  await expect(second.getByText('A second one.')).toBeVisible();

  await notice.getByRole('button', { name: 'Edit' }).click();
  await notice.getByRole('textbox', { name: 'Message' }).fill('We ship on Friday.');
  await expectAccessible(page);
  await notice.getByRole('button', { name: 'Send' }).click();
  await expect(page.getByText('Release')).toBeHidden();
});
