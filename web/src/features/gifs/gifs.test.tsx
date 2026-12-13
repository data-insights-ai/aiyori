// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../mocks/http';
import { problem } from '../../mocks/problem';
import { server } from '../../mocks/server';
import { state } from '../chat/mocks/chatState';
import { resetGifMock } from './mocks/gifs';
import { askForReducedMotion, chatPages, engineering, renderChat, send } from '../chat/testing';
import { GifSettings as GifSearchAdminPage } from './GifSettingsPanel';

// GIF search on the mocks (src/features/gifs/mocks/gifs.ts): off until an admin enables
// it with a key; Ada, signed in, is an admin.

function renderAt(path: string) {
  renderChat(path, [...chatPages, { path: '/admin/gifs', component: GifSearchAdminPage }]);
}

const composer = () => screen.findByLabelText('Message #engineering');
const chosen = () => screen.queryByRole('figure', { name: 'GIF for this message' });

/** Opens `/gif` with a search and adds the GIF named title to the draft. */
async function choose(search: string, title: string) {
  await send(await composer(), `/gif ${search}`);
  const dialog = await screen.findByRole('dialog', { name: 'Choose a GIF' });
  await userEvent.click(
    await within(dialog).findByRole('button', { name: `Add the GIF “${title}”` }),
  );
}

test('an admin turns on GIF search with a key, never without one', async () => {
  renderAt('/admin/gifs');
  const section = within(await screen.findByRole('region', { name: 'GIPHY' }));
  expect(section.getByText('Off')).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  await userEvent.click(section.getByRole('checkbox', { name: 'Turn on GIF search' }));
  await userEvent.click(screen.getByRole('button', { name: 'Save GIF search' }));
  expect(
    await screen.findByText('Enter a GIPHY API key to turn on GIF search.'),
  ).toBeInTheDocument();
  await userEvent.type(screen.getByLabelText('GIPHY API key'), 'giphy-key-1234');
  await userEvent.click(screen.getByRole('button', { name: 'Save GIF search' }));
  expect(await section.findByText('Stored')).toBeInTheDocument();
  expect(section.getByText('On')).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  expect(section.getByLabelText('GIPHY API key')).toHaveValue('');
  expect(section.getByText('A key is stored. Enter a new one to replace it.')).toBeInTheDocument();
});

test('/gif finds GIFs in boxes of their shape, which play while hovered', async () => {
  resetGifMock({ enabled: true, keySet: true });
  renderAt(`/channels/${engineering}`);
  await send(await composer(), '/gif cat');
  const dialog = await screen.findByRole('dialog', { name: 'Choose a GIF' });
  expect(await within(dialog).findByRole('status')).toHaveTextContent('2 GIFs found');
  expect(within(dialog).getByText('Powered by GIPHY')).toBeInTheDocument();
  const pick = within(dialog).getByRole('button', { name: 'Add the GIF “Cat typing”' });
  const frame = pick.querySelector('.gif-frame');
  expect(frame).toHaveStyle({ '--gif-ratio': '260 / 200' });
  // Tinted until the image is there.
  expect(frame).toHaveAttribute('data-state', 'loading');
  const preview = pick.querySelector('img');
  expect(preview).toHaveAttribute('src', '/api/v1/gifs/cat2/image?still=true');
  fireEvent.load(preview as HTMLImageElement);
  expect(frame).toHaveAttribute('data-state', 'loaded');
  await userEvent.hover(pick);
  expect(preview).toHaveAttribute('src', '/api/v1/gifs/cat2/image');
});

test('a GIF that cannot be loaded shows its title, not a broken image', async () => {
  resetGifMock({ enabled: true, keySet: true });
  renderAt(`/channels/${engineering}`);
  await send(await composer(), '/gif ship');
  const dialog = await screen.findByRole('dialog', { name: 'Choose a GIF' });
  const pick = await within(dialog).findByRole('button', { name: 'Add the GIF “Ship it”' });
  fireEvent.error(pick.querySelector('img') as HTMLImageElement);
  expect(pick.querySelector('img')).toBeNull();
  expect(within(pick).getByText('Ship it')).toBeInTheDocument();
  expect(pick.querySelector('.gif-frame')).toHaveAttribute('data-state', 'failed');
});

test('a search that fails says so, never that no GIFs were found', async () => {
  resetGifMock({ enabled: true, keySet: true });
  server.use(
    http.get('/gifs', ({ response }) => response('default').json(problem(502), { status: 502 })),
  );
  renderAt(`/channels/${engineering}`);
  await send(await composer(), '/gif cat');
  const dialog = await screen.findByRole('dialog', { name: 'Choose a GIF' });
  expect(await within(dialog).findByRole('alert')).toBeInTheDocument();
  expect(within(dialog).getByRole('status')).toHaveTextContent('');
  expect(within(dialog).queryByText('No GIFs found. Try other words.')).not.toBeInTheDocument();
});

test('a chosen GIF waits in the draft and goes with the text on Send', async () => {
  resetGifMock({ enabled: true, keySet: true });
  renderAt(`/channels/${engineering}`);
  const before = state.messages.length;
  await choose('cat', 'Dancing cat');
  expect(screen.queryByRole('dialog', { name: 'Choose a GIF' })).not.toBeInTheDocument();
  const preview = chosen();
  expect(preview).not.toBeNull();
  expect(within(preview as HTMLElement).getByRole('img', { name: 'Dancing cat' })).toHaveAttribute(
    'src',
    '/api/v1/gifs/cat1/image?still=true',
  );
  expect(state.messages).toHaveLength(before);
  await send(await composer(), 'look at this');
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe(
      'look at this\n\n![Dancing cat](/api/v1/gifs/cat1/image#200x200)',
    );
  });
  // The composer clears once the page has the server's answer, after the
  // server stored the message.
  await waitFor(() => {
    expect(chosen()).not.toBeInTheDocument();
  });
  // In the message the GIF keeps its size free from the start and plays on its toggle.
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const gif = await within(feed).findByRole('img', { name: 'Dancing cat' });
  expect(gif.closest('.gif-frame')).toHaveStyle({
    '--gif-ratio': '200 / 200',
    '--gif-width': '200px',
  });
  expect(gif).toHaveAttribute('src', '/api/v1/gifs/cat1/image?still=true');
  await userEvent.click(within(feed).getByRole('button', { name: 'Play the GIF “Dancing cat”' }));
  expect(gif).toHaveAttribute('src', '/api/v1/gifs/cat1/image');
  await userEvent.click(within(feed).getByRole('button', { name: 'Pause the GIF “Dancing cat”' }));
  expect(gif).toHaveAttribute('src', '/api/v1/gifs/cat1/image?still=true');
});

test('a chosen GIF is sent alone, or taken out again before', async () => {
  resetGifMock({ enabled: true, keySet: true });
  renderAt(`/channels/${engineering}`);
  await choose('cat', 'Dancing cat');
  await choose('ship', 'Ship it');
  // A second choice replaces the first.
  const preview = within(chosen() as HTMLElement);
  expect(preview.getByRole('img', { name: 'Ship it' })).toBeInTheDocument();
  await userEvent.click(preview.getByRole('button', { name: 'Remove the GIF “Ship it”' }));
  expect(chosen()).not.toBeInTheDocument();
  expect(await composer()).toHaveFocus();
  expect(screen.getByRole('button', { name: 'Send' })).toHaveAttribute('aria-disabled', 'true');
  await choose('cat', 'Dancing cat');
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe('![Dancing cat](/api/v1/gifs/cat1/image#200x200)');
  });
});

test('while GIF search is off, /gif is no command and a posted GIF shows as its title', async () => {
  renderAt(`/channels/${engineering}`);
  const text = await composer();
  await userEvent.type(text, '/gi');
  expect(screen.queryByRole('option', { name: /^\/gif/ })).not.toBeInTheDocument();
  await userEvent.clear(text);
  await send(text, '![Ship it](/api/v1/gifs/ship1/image#356x200)');
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  expect(await within(feed).findByText('Ship it')).toBeInTheDocument();
  expect(within(feed).queryByRole('img', { name: 'Ship it' })).not.toBeInTheDocument();
});

test('for readers who ask for reduced motion a GIF never plays and has no toggle', async () => {
  askForReducedMotion();
  resetGifMock({ enabled: true, keySet: true });
  renderAt(`/channels/${engineering}`);
  await send(await composer(), '![Ship it](/api/v1/gifs/ship1/image)');
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const gif = await within(feed).findByRole('img', { name: 'Ship it' });
  expect(gif).toHaveAttribute('src', '/api/v1/gifs/ship1/image?still=true');
  expect(within(feed).queryByRole('button', { name: /GIF “Ship it”/ })).not.toBeInTheDocument();
});
