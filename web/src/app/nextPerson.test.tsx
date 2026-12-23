// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http, HttpResponse } from 'msw';

import { api } from '../api/client';
import { fieldText, general } from '../features/chat/testing';
import { mockDocument } from '../features/documents/mocks/documents';
import { mockAccounts, mockSignInAs } from '../features/identity/mocks/identity';
import { ceremonies } from '../features/identity/webauthn';
import { server } from '../mocks/server';
import { renderApp } from './testing';

const box = () => screen.findByRole('textbox', { name: 'Message #general' });

/** Ada's #general with a text she did not send; `hear` is what another tab
 * says of who is signed in, after which this one asks the server. */
async function adaWriting() {
  const [ada, bob] = mockAccounts();
  if (!ada || !bob) throw new Error('no mock accounts');
  // The router of a test has a history of its own; the page to come back to
  // is read from the browser's address.
  window.history.replaceState(null, '', `/channels/${general}`);
  const router = renderApp(`/channels/${general}`);
  await userEvent.click(await box());
  await userEvent.paste('for Ada only');
  const otherTab = new BroadcastChannel('aiyori-account');
  onTestFinished(() => {
    otherTab.close();
  });
  const at = () => router.state.location.pathname;
  const hear = (userId: string) => {
    otherTab.postMessage(userId);
  };
  return { ada, bob, router, at, hear };
}

test('another person signed in in another tab starts at home, without the text', async () => {
  const { bob, router, at, hear } = await adaWriting();
  mockSignInAs(bob.id);
  hear(bob.id);
  await waitFor(() => {
    expect(at()).not.toBe(`/channels/${general}`);
  });
  await screen.findByRole('navigation', { name: 'Workspace' });
  await act(() => router.navigate({ to: '/channels/$channelId', params: { channelId: general } }));
  expect(fieldText(await box())).toBe('');
  const drafts = await api.GET('/drafts', { params: { query: { channelId: general } } });
  expect(drafts.data?.items).toEqual([]);
});

test('edits of a document that were not sent go from the device with their person', async () => {
  const [ada, bob] = mockAccounts();
  if (!ada || !bob) throw new Error('no mock accounts');
  const { id } = mockDocument(general, 'Plan', ada.id);
  server.use(http.post('/api/v1/channel-documents/:id/commits', () => HttpResponse.error()));
  const mine = () => Object.keys(localStorage).filter((k) => k.includes(`.${ada.id}`));
  renderApp(`/channels/${general}/documents/${id}`);
  const text = await screen.findByRole('textbox', { name: 'Text of Plan' });
  await userEvent.click(text);
  await userEvent.paste('for the board only');
  await waitFor(() => {
    expect(mine()).not.toEqual([]);
  });
  localStorage.setItem(`aiyori.document.${bob.id}.${id}`, '{}');
  mockSignInAs(bob.id);
  const otherTab = new BroadcastChannel('aiyori-account');
  onTestFinished(() => {
    otherTab.close();
  });
  otherTab.postMessage(bob.id);
  await waitFor(() => {
    expect(text).not.toBeInTheDocument();
  });
  await screen.findByRole('navigation', { name: 'Workspace' });
  expect(mine()).toEqual([]);
  expect(localStorage.getItem(`aiyori.document.${bob.id}.${id}`)).not.toBeNull();
});

test.each([
  ['the same person goes on where the session ended', true],
  ['another person starts at home', false],
])('after a session that ended, %s', async (_, same) => {
  const { ada, bob, at, hear } = await adaWriting();
  await api.POST('/logout');
  hear('nobody');
  const signIn = await screen.findByRole('button', { name: 'Sign in with a passkey' });
  vi.spyOn(ceremonies, 'getPasskey').mockImplementationOnce(() => {
    mockSignInAs(same ? ada.id : bob.id);
    return Promise.resolve({ id: 'credential' });
  });
  await userEvent.click(signIn);
  await screen.findByRole('navigation', { name: 'Workspace' });
  if (same) expect(at()).toBe(`/channels/${general}`);
  else expect(at()).not.toBe(`/channels/${general}`);
});
