// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { http } from 'msw';

import { server } from '../../../../mocks/server';
import {
  chooseMessageAction,
  engineering,
  fieldText,
  general,
  renderChat,
  send,
} from '../../testing';

const box = () => screen.findByRole('textbox', { name: 'Message #general' });
const editor = () => screen.findByRole('textbox', { name: 'Edit message' });

/** #general with a message of one's own. */
async function withOwn() {
  const router = renderChat(`/channels/${general}`);
  await send(await box(), 'my message');
  const text = await within(await screen.findByRole('feed')).findByText('my message');
  const article = text.closest<HTMLElement>('article');
  if (!article) throw new Error('no article');
  return { router, article };
}

test('after an edit the focus is back in the composer, or on the message', async () => {
  const { article } = await withOwn();
  await userEvent.click(await box());
  await userEvent.keyboard('{ArrowUp}');
  await waitFor(async () => {
    expect(await editor()).toHaveFocus();
  });
  await userEvent.keyboard('{Escape}');
  expect(await box()).toHaveFocus();

  await userEvent.keyboard('{ArrowUp}');
  await waitFor(async () => {
    expect(await editor()).toHaveFocus();
  });
  await userEvent.keyboard(' changed{Enter}');
  await waitFor(async () => {
    expect(await box()).toHaveFocus();
  });

  await chooseMessageAction(article, 'Edit');
  await waitFor(async () => {
    expect(await editor()).toHaveFocus();
  });
  await userEvent.keyboard('{Escape}');
  expect(article).toHaveFocus();
});

test('an edit goes on when the person is back in the conversation', async () => {
  const { router, article } = await withOwn();
  await chooseMessageAction(article, 'Edit');
  const field = await editor();
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
  await userEvent.keyboard(' half');
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  await screen.findByRole('textbox', { name: 'Message #engineering' });
  await router.navigate({ to: '/channels/$channelId', params: { channelId: general } });
  expect(fieldText(await editor())).toBe('my message half');
  // Cancelled, it is gone for good.
  await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  await chooseMessageAction(
    (await within(await screen.findByRole('feed')).findByText('my message')).closest(
      'article',
    ) as HTMLElement,
    'Edit',
  );
  expect(fieldText(await editor())).toBe('my message');
});

test('what is typed while an edit is saved stays, and saves next, in order', async () => {
  const { article } = await withOwn();
  const saved: string[] = [];
  const waiting: (() => void)[] = [];
  server.use(
    http.patch('/api/v1/messages/:id', async ({ request }) => {
      saved.push(((await request.clone().json()) as { markdown: string }).markdown);
      await new Promise<void>((resolve) => waiting.push(resolve));
      return undefined;
    }),
  );
  const answer = async () => {
    await waitFor(() => {
      expect(waiting).toHaveLength(1);
    });
    waiting.shift()?.();
  };
  await chooseMessageAction(article, 'Edit');
  const field = await editor();
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
  await userEvent.keyboard(' one{Enter}');
  await userEvent.keyboard(' two');
  await answer();
  // Saved: Save may be chosen again.
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  });
  expect(fieldText(await editor())).toBe('my message one two');
  await userEvent.keyboard('{Enter}');
  await answer();
  await waitFor(() => {
    expect(screen.queryByRole('textbox', { name: 'Edit message' })).not.toBeInTheDocument();
  });
  expect(saved).toEqual(['my message one', 'my message one two']);
});
