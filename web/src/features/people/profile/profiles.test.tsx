// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { server } from '../../../mocks/server';
import { bobPng } from '../mocks/avatarSeed';
import { mockGooglePicture } from '../mocks/profiles';
import { ChannelRoute } from '../../chat/conversation/ChannelRoute';
import { channelSearch } from '../../chat/conversation/channelSearch';
import { renderChat } from '../../chat/testing';
import { DirectRoute } from '../../chat/conversation/DirectRoute';
import { EditProfilePage } from './EditProfilePage';
import { ProfileRoute } from './ProfilePage';

// On the mocks (src/features/people/mocks/profiles.ts), signed in as Ada: Bob and Carla
// have a picture, Ada and Devika show initials.
const engineering = '0193a5d0-0000-7000-9000-000000000006';
const bob = '0193a5d0-0000-7000-8000-000000000002';
const carla = '0193a5d0-0000-7000-8000-000000000003';
const ada = '0193a5d0-0000-7000-8000-000000000001';
const notes = '0193a5d0-0000-7000-8000-0000000000e3';

/** The pages these tests visit, under the app's route ids. */
function renderAt(path: string) {
  return renderChat(path, [
    { path: '/channels/$channelId', component: ChannelRoute, validateSearch: channelSearch },
    { path: '/direct/$userId', component: DirectRoute },
    { path: '/people/$userId', component: ProfileRoute },
    { path: '/settings/profile', component: EditProfilePage },
  ]);
}

test('messages show avatars, and a name opens the profile card', async () => {
  const router = renderAt(`/channels/${engineering}`);
  const log = await screen.findByRole('feed', { name: 'Messages' });
  const [name] = await within(log).findAllByRole('button', { name: 'Bob' });
  expect(log.querySelector(`img[src*="/users/${bob}/avatar"]`)).not.toBeNull();
  await userEvent.click(name as HTMLElement);
  const card = await screen.findByRole('dialog', { name: 'Bob' });
  expect(await within(card).findByText('Backend engineer')).toBeInTheDocument();
  expect(within(card).getByText(/local time/)).toBeInTheDocument();
  expect(within(card).getByRole('img', { name: 'Picture of Bob' })).toBeInTheDocument();
  await userEvent.click(within(card).getByRole('link', { name: 'View profile' }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe(`/people/${bob}`);
  });
});

test('someone’s local time follows the reader’s clock', async () => {
  await api.PATCH('/me/preferences', { body: { timeFormat: 'h24' } });
  renderAt(`/people/${bob}`);
  const time = await screen.findByTitle('America/New_York');
  expect(time.textContent).toMatch(/^\d{2}:\d{2} \(/);
});

test('the profile card of someone without a picture shows initials and messages them', async () => {
  const router = renderAt(`/channels/${engineering}`);
  const log = await screen.findByRole('feed', { name: 'Messages' });
  const [ada] = await within(log).findAllByRole('button', { name: 'Ada Admin' });
  await userEvent.click(ada as HTMLElement);
  const card = await screen.findByRole('dialog', { name: 'Ada Admin' });
  expect(within(card).getByRole('img', { name: 'Picture of Ada Admin' })).toHaveTextContent('AA');
  // One's own card opens the notes to self, once the profile is there.
  expect(await within(card).findByRole('link', { name: 'Message' })).toHaveAttribute(
    'href',
    expect.stringMatching(/^\/direct\//),
  );
  await userEvent.keyboard('{Escape}');
  const [bobName] = within(log).getAllByRole('button', { name: 'Bob' });
  await userEvent.click(bobName as HTMLElement);
  await userEvent.click(
    await within(await screen.findByRole('dialog', { name: 'Bob' })).findByRole('link', {
      name: 'Message',
    }),
  );
  // /direct/$userId opens the conversation and takes its place in the history.
  await waitFor(() => {
    expect(router.state.location.pathname).toMatch(/^\/channels\/(?!${engineering})/);
  });
});

test('a profile page shows what the person shares and the channels in common', async () => {
  renderAt(`/people/${carla}`);
  expect(await screen.findByRole('heading', { name: /Carla Reyes/, level: 1 })).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'carla@example.org' })).toHaveAttribute(
    'href',
    'mailto:carla@example.org',
  );
  expect(screen.getByText('she/her')).toBeInTheDocument();
  // The fact's label says "Local time"; its value does not repeat it.
  expect(screen.getByText('Local time')).toBeInTheDocument();
  expect(screen.queryByText(/local time/)).not.toBeInTheDocument();
  const shared = screen.getByRole('heading', { name: 'Channels you share' }).closest('section');
  expect(
    await within(shared as HTMLElement).findByRole('link', { name: '#general' }),
  ).toBeInTheDocument();
});

test('one edits one’s own profile', async () => {
  renderAt('/settings/profile');
  const details = within(await screen.findByRole('region', { name: 'Details' }));
  await userEvent.click(details.getByRole('button', { name: 'Edit' }));
  const title = details.getByLabelText('Title');
  await userEvent.clear(title);
  await userEvent.type(title, 'Founder');
  await userEvent.selectOptions(screen.getByLabelText('Time zone'), 'Europe/Vienna');
  await userEvent.click(details.getByRole('checkbox', { name: /Show my email address/ }));
  await userEvent.click(details.getByRole('button', { name: 'Save' }));
  expect(await details.findByText('Founder')).toBeInTheDocument();
  expect(details.getByText('Europe/Vienna')).toBeInTheDocument();
  expect(screen.getByRole('img', { name: 'Picture of Ada Admin' })).toHaveTextContent('AA');
});

test('saving one’s profile sends only what was edited', async () => {
  const sent: unknown[] = [];
  const record = ({ request }: { request: Request }) => {
    if (request.method === 'PATCH' && request.url.endsWith('/me/profile'))
      void request
        .clone()
        .json()
        .then((body) => sent.push(body));
  };
  server.events.on('request:start', record);
  try {
    renderAt('/settings/profile');
    const details = within(await screen.findByRole('region', { name: 'Details' }));
    await userEvent.click(details.getByRole('button', { name: 'Edit' }));
    await userEvent.type(details.getByLabelText(/^Pronouns/), 'she/her');
    await userEvent.click(details.getByRole('button', { name: 'Save' }));
    expect(await details.findByText('she/her')).toBeInTheDocument();
    expect(sent).toEqual([{ pronouns: 'she/her' }]);
  } finally {
    server.events.removeListener('request:start', record);
  }
});

/** Opens the Picture section's Edit, does `change` and saves. */
async function editPicture(change: () => Promise<void>) {
  const picture = within(await screen.findByRole('region', { name: 'Picture' }));
  await userEvent.click(picture.getByRole('button', { name: 'Edit' }));
  await change();
  await userEvent.click(picture.getByRole('button', { name: 'Save' }));
  return picture;
}

const uploadPicture = () =>
  editPicture(async () => {
    const file = new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], 'me.png', {
      type: 'image/png',
    });
    await userEvent.upload(document.getElementById('profile-avatar') as HTMLInputElement, file);
  });

const removePicture = (name: string) =>
  editPicture(async () => {
    await userEvent.click(screen.getByRole('checkbox', { name }));
  });

const adaPicture = () => screen.getByRole('img', { name: 'Picture of Ada Admin' });

test('one changes the picture with Edit and removes it the same way', async () => {
  renderAt('/settings/profile');
  await uploadPicture();
  await waitFor(() => {
    expect(adaPicture().tagName).toBe('IMG');
  });
  await removePicture('Remove picture');
  await waitFor(() => {
    expect(adaPicture()).toHaveTextContent('AA');
  });
});

test('an upload shows over the Google picture, which removing it brings back', async () => {
  mockGooglePicture(ada, bobPng);
  renderAt('/settings/profile');
  expect(await screen.findByText('From your Google account')).toBeInTheDocument();
  const picture = await uploadPicture();
  expect(await picture.findByText('Uploaded by you')).toBeInTheDocument();
  await removePicture('Remove picture');
  expect(await picture.findByText('From your Google account')).toBeInTheDocument();
  expect(adaPicture().tagName).toBe('IMG');
  await removePicture('Remove the Google picture until your next sign-in with Google');
  await waitFor(() => {
    expect(adaPicture()).toHaveTextContent('AA');
  });
});

test('an assistant shows its own initials and badge, and its profile its owner', async () => {
  renderAt(`/channels/${engineering}`);
  const log = await screen.findByRole('feed', { name: 'Messages' });
  const [helper] = await within(log).findAllByRole('button', { name: 'Profile of Release Helper' });
  expect(helper).toHaveTextContent('RH');
  expect(within(log).getAllByText('Agent').length).toBeGreaterThan(0);
  renderAt(`/people/${notes}`);
  expect(await screen.findByRole('heading', { name: /Bob's Notes/, level: 1 })).toBeInTheDocument();
  expect(screen.getByRole('img', { name: "Picture of Bob's Notes" })).toHaveTextContent('BN');
  expect(await screen.findByRole('link', { name: 'Bob' })).toBeInTheDocument();
});

test('names come by id, each account once, and a disabled author keeps a name', async () => {
  await api.POST('/users/{userId}/disable', { params: { path: { userId: bob } } });
  const asked: string[] = [];
  server.events.on('request:start', ({ request }) => {
    const url = new URL(request.url);
    if (url.pathname.endsWith('/directory/entries')) asked.push(...url.searchParams.getAll('id'));
  });
  renderAt(`/channels/${engineering}`);
  const log = await screen.findByRole('feed', { name: 'Messages' });
  expect((await within(log).findAllByRole('button', { name: 'Bob' })).length).toBeGreaterThan(0);
  expect(asked).toContain(bob);
  expect(new Set(asked).size).toBe(asked.length);
  server.events.removeAllListeners();
});

test('a hidden time zone is nobody else’s to see, and stays hidden', async () => {
  await api.PATCH('/me/profile', { body: { timeZone: 'Europe/Madrid' } });
  renderAt('/settings/profile');
  const details = within(await screen.findByRole('region', { name: 'Details' }));
  await userEvent.click(details.getByRole('button', { name: 'Edit' }));
  await userEvent.click(details.getByRole('checkbox', { name: /^Show my local time/ }));
  await userEvent.click(details.getByRole('button', { name: 'Save' }));
  await details.findByRole('button', { name: 'Edit' });
  const { data } = await api.GET('/users/{userId}/profile', { params: { path: { userId: ada } } });
  // Their own times still follow it.
  expect(data).toMatchObject({ timeZone: 'Europe/Madrid', timeZoneHidden: true });
  expect(details.getByText('Show my local time').nextSibling).toHaveTextContent('No');
});

test('what is typed into the profile is kept while another section is open', async () => {
  const router = renderAt('/settings/profile');
  const region = async () => within(await screen.findByRole('region', { name: 'Details' }));
  let details = await region();
  await userEvent.click(details.getByRole('button', { name: 'Edit' }));
  await userEvent.type(details.getByLabelText(/^Pronouns/), 'she/her');
  await act(() => router.navigate({ to: '/people/$userId', params: { userId: bob } }));
  expect(await screen.findByRole('heading', { name: /Bob/ })).toBeInTheDocument();
  await act(() => router.navigate({ to: '/settings/profile' }));
  details = await region();
  expect(details.getByLabelText(/^Pronouns/)).toHaveValue('she/her');
  await userEvent.click(details.getByRole('button', { name: 'Cancel' }));
  expect(await details.findByRole('button', { name: 'Edit' })).toBeInTheDocument();
  expect(details.queryByText('she/her')).toBeNull();
});
