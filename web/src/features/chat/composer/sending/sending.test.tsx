// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Toasts } from '@data-insights-ai/ui';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { http as anyHttp, HttpResponse } from 'msw';

import { api } from '../../../../api/client';
import { server } from '../../../../mocks/server';
import { resetKept } from '../../../../ui/keptState';
import { endAccount } from '../../../identity';
import { composerPlace } from '../../actions';
import { engineering, fieldText, general, renderChat, send } from '../../testing';
import { textAt } from './text';

const box = (name = 'general') => screen.findByRole('textbox', { name: `Message #${name}` });
const drafts = async () => (await api.GET('/drafts')).data?.items.map((d) => d.snippet) ?? [];
const serverError = () =>
  HttpResponse.json({ type: 'about:blank', title: 'broken', status: 500 }, { status: 500 });

/** Holds every post back until `answer`, which lets it through or fails
 * it, and collects what was posted. */
function heldPosts() {
  const posted: string[] = [];
  const waiting: ((fails: boolean) => void)[] = [];
  server.use(
    anyHttp.post('/api/v1/channels/:id/messages', async ({ request }) => {
      const { markdown } = (await request.clone().json()) as { markdown: string };
      posted.push(markdown);
      const fails = await new Promise<boolean>((resolve) => waiting.push(resolve));
      return fails ? serverError() : undefined;
    }),
  );
  return {
    posted,
    answer: async (fails = false, before?: () => void) => {
      await waitFor(() => {
        expect(waiting).not.toHaveLength(0);
      });
      before?.();
      waiting.shift()?.(fails);
    },
  };
}

test('what is written while a message is on its way stays, and goes next, in order', async () => {
  const posts = heldPosts();
  renderChat(`/channels/${general}`);
  const field = await box();
  await send(field, 'first');
  await waitFor(() => {
    expect(posts.posted).toEqual(['first']);
  });
  expect(fieldText(field)).toBe('');
  await send(field, 'second');
  await userEvent.paste('third, still being wr');
  await posts.answer();
  await posts.answer();
  expect(await screen.findByText('second')).toBeInTheDocument();
  expect(posts.posted).toEqual(['first', 'second']);
  await userEvent.type(field, 'itten');
  expect(fieldText(field)).toBe('third, still being written');
});

test('the Enter that confirms a composed word in Safari sends nothing', async () => {
  const posts = heldPosts();
  renderChat(`/channels/${general}`);
  const field = await box();
  await userEvent.click(field);
  await userEvent.paste('東京');
  // Safari has ended the composition by then: only the key code tells.
  fireEvent.keyDown(field, { key: 'Enter', keyCode: 229 });
  expect(fieldText(field)).toContain('東京');
  fireEvent.keyDown(field, { key: 'Enter', keyCode: 13 });
  expect(fieldText(field)).toBe('');
  await waitFor(() => {
    expect(posts.posted).toHaveLength(1);
  });
  await posts.answer();
});

test('messages that fail give their texts back in order, before newer text', async () => {
  const posts = heldPosts();
  renderChat(`/channels/${general}`);
  const field = await box();
  await send(field, 'one');
  await send(field, 'two');
  await userEvent.paste('newer');
  await posts.answer(true);
  await posts.answer(true);
  await waitFor(() => {
    expect(fieldText(field)).toBe('one\ntwo\nnewer');
  });
  expect(screen.getByRole('alert')).toHaveTextContent('Something went wrong');
});

test('a message sent before the person leaves is not offered again', async () => {
  const posts = heldPosts();
  const router = renderChat(`/channels/${general}`);
  await send(await box(), 'sent once');
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  await box('engineering');
  await posts.answer();
  await router.navigate({ to: '/channels/$channelId', params: { channelId: general } });
  expect(await screen.findByText('sent once')).toBeInTheDocument();
  expect(fieldText(await box())).toBe('');
  expect(await drafts()).not.toContain('sent once');
});

test('a draft saved before its message was sent goes with it when the person left meanwhile', async () => {
  const posts = heldPosts();
  await api.PUT('/drafts', { body: { channelId: general, markdown: 'saved before' } });
  const router = renderChat(`/channels/${general}`);
  const field = await box();
  await waitFor(() => {
    expect(fieldText(field)).toBe('saved before');
  });
  await userEvent.click(field);
  await userEvent.keyboard('{Enter}');
  await waitFor(() => {
    expect(posts.posted).toEqual(['saved before']);
  });
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  await box('engineering');
  await posts.answer();
  await waitFor(async () => {
    expect(await drafts()).not.toContain('saved before');
  });
});

test('a message on its way from a place the person left is a draft when the page closes', async () => {
  const posts = heldPosts();
  const router = renderChat(`/channels/${general}`);
  await send(await box(), 'not there yet');
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  await userEvent.click(await box('engineering'));
  await userEvent.paste('and this one');
  window.dispatchEvent(new Event('pagehide'));
  await waitFor(async () => {
    expect(await drafts()).toEqual(expect.arrayContaining(['not there yet', 'and this one']));
  });
  // Saved while it was on its way, not because it failed and came back.
  expect(textAt(composerPlace(general, undefined))).toBe('');
  await posts.answer();
});

test('a message the server took is no draft when the page closes before the feed shows it', async () => {
  const posts = heldPosts();
  await api.PUT('/drafts', { body: { channelId: general, markdown: 'arrived' } });
  renderChat(`/channels/${general}`);
  const field = await box();
  await waitFor(() => {
    expect(fieldText(field)).toBe('arrived');
  });
  await userEvent.click(field);
  await userEvent.keyboard('{Enter}');
  await waitFor(() => {
    expect(posts.posted).toEqual(['arrived']);
  });
  let show: () => void = () => undefined;
  const shown = new Promise<void>((resolve) => {
    show = resolve;
  });
  const refetched = vi.fn();
  server.use(
    anyHttp.get('/api/v1/channels/:id/messages', async () => {
      refetched();
      await shown;
      return undefined;
    }),
  );
  await posts.answer();
  await waitFor(() => {
    expect(refetched).toHaveBeenCalled();
  });
  window.dispatchEvent(new Event('pagehide'));
  await waitFor(async () => {
    expect(await drafts()).not.toContain('arrived');
  });
  show();
});

test('a message that fails after the person left says so and waits in its field', async () => {
  const posts = heldPosts();
  render(<Toasts dismissLabel="Dismiss" />);
  const router = renderChat(`/channels/${general}`);
  await send(await box(), 'please read');
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  await box('engineering');
  await posts.answer(true);
  const toast = await screen.findByText(/^Your message to #general was not sent/);
  expect(toast).toBeInTheDocument();
  // Once: the app says a failed change itself only when nothing else does,
  // two timeouts after it failed (ui/failedChanges.ts).
  for (let i = 0; i < 3; i++) await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
  expect(screen.queryByText(/^Something went wrong/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Open' }));
  expect(fieldText(await box())).toBe('please read');
  await waitFor(async () => {
    expect(await drafts()).toContain('please read');
  });
});

test('signing out ends what is on its way: no text comes back, the next message stays', async () => {
  const posts = heldPosts();
  renderChat(`/channels/${general}`);
  const field = await box();
  await send(field, 'on its way');
  await send(field, 'behind it');
  await posts.answer(true, endAccount);
  // Another call and its answer: what the failed one leads to is through.
  await act(() => api.GET('/channels'));
  expect(posts.posted).toEqual(['on its way']);
  expect(fieldText(field)).toBe('');
});

test('a file still uploading as its person signs out is not touched as the next one', async () => {
  let land: () => void = () => undefined;
  const landed = new Promise<void>((resolve) => {
    land = resolve;
  });
  const uploading = vi.fn();
  const deleted = vi.fn(() => new HttpResponse(null, { status: 204 }));
  server.use(
    anyHttp.post('/api/v1/channels/:id/attachments', async () => {
      uploading();
      await landed;
      return undefined;
    }),
    anyHttp.delete('/api/v1/attachments/:id', deleted),
  );
  renderChat(`/channels/${general}`);
  drop(await box(), new File(['x'], 'plan.txt'));
  await waitFor(() => {
    expect(uploading).toHaveBeenCalled();
  });
  act(() => {
    endAccount();
    resetKept();
  });
  land();
  await act(() => api.GET('/channels'));
  await act(() => api.GET('/channels'));
  expect(deleted).not.toHaveBeenCalled();
  expect(screen.queryByText('plan.txt')).not.toBeInTheDocument();
});

const drop = (field: HTMLElement, file: File) => {
  const form = field.closest('form');
  if (!form) throw new Error('no composer');
  fireEvent.drop(form, { dataTransfer: { types: ['Files'], files: [file] } });
};
const files = () => screen.findByRole('list', { name: 'Files for this message' });

test('chosen files wait for the person who looks elsewhere, also one still uploading', async () => {
  let land: () => void = () => undefined;
  const landed = new Promise<void>((resolve) => {
    land = resolve;
  });
  server.use(
    anyHttp.post('/api/v1/channels/:id/attachments', async () => {
      await landed;
      return undefined;
    }),
  );
  const router = renderChat(`/channels/${general}`);
  drop(await box(), new File(['x'], 'plan.txt'));
  expect(await within(await files()).findByText('plan.txt')).toBeInTheDocument();
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  await box('engineering');
  expect(screen.queryByText('plan.txt')).not.toBeInTheDocument();
  act(land);
  await router.navigate({ to: '/channels/$channelId', params: { channelId: general } });
  await box();
  expect(await within(await files()).findByText('ready')).toBeInTheDocument();
});

test('a file that cannot go holds the message until it is taken out', async () => {
  const posts = heldPosts();
  server.use(anyHttp.post('/api/v1/channels/:id/attachments', serverError));
  renderChat(`/channels/${general}`);
  const field = await box();
  drop(field, new File(['x'], 'broken.txt'));
  expect(await within(await files()).findByText('upload failed')).toBeInTheDocument();
  await send(field, 'see the file');
  expect(await screen.findByText(/^Not sent: a file could not be attached/)).toBeInTheDocument();
  expect(fieldText(field)).toBe('see the file');
  await userEvent.click(screen.getByRole('button', { name: 'Remove broken.txt' }));
  await userEvent.click(field);
  await userEvent.keyboard('{Enter}');
  await posts.answer();
  expect(posts.posted).toEqual(['see the file']);
});
