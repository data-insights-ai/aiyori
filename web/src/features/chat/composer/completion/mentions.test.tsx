// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../../app/queryClient';
import { addDirect, state } from '../../mocks/chatState';
import { mockAccounts, mockMeAs, resetIdentityMock } from '../../../identity/mocks/identity';
import { mockMentionWithoutMembership } from '../../../invocations/mocks/invocations';
import { renderChat } from '../../testing';
import { Markdown } from '../../markdown/Markdown';
import { mentionAt } from '../../markdown/mentionText';

const general = '0193a5d0-0000-7000-9000-000000000001';
const people = () => {
  const [ada, bob, carla] = mockAccounts();
  if (!ada || !bob || !carla) throw new Error('no mock accounts');
  return { ada, bob, carla };
};

test('a mention is typed where an @ starts a word', () => {
  expect(mentionAt('hi @car', 7)).toEqual({ start: 3, query: 'car' });
  expect(mentionAt('hi @', 4)).toEqual({ start: 3, query: '' });
  expect(mentionAt('mail me@car', 11)).toBeUndefined();
  expect(mentionAt('hi @carla x', 11)).toBeUndefined();
});

test('a mention shows the current name as a chip; code and unknown ids keep the token', async () => {
  resetIdentityMock(true);
  const { ada, bob } = people();
  const unknown = '0193a5d0-0000-7000-8000-0000000000ff';
  const { container } = render(
    <QueryClientProvider client={createQueryClient()}>
      <Markdown id="m1" text={`hi <@${bob.id}>, <@${ada.id}> and <@${unknown}> \`<@${bob.id}>\``} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('@Bob')).toHaveClass('mention');
  expect(await screen.findByText('@Ada Admin')).toHaveClass('mention', 'is-me');
  expect(container.querySelector(`[data-mention="${unknown}"]`)).toHaveTextContent(`<@${unknown}>`);
  expect(container.querySelector(`[data-mention="${unknown}"]`)).not.toHaveClass('mention');
  expect(container.querySelector('code')).toHaveTextContent(`<@${bob.id}>`);
});

test('typing @ lists the members, and the one taken is sent as a token', async () => {
  const { carla } = people();
  renderChat(`/channels/${general}`);
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, 'Thanks @car');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  expect(
    within(list)
      .getAllByRole('option')
      .map((o) => o.textContent),
  ).toEqual(['Carla Reyes']);
  // Carla has a picture (src/features/people/mocks/profiles.ts); without one the initials show.
  expect(within(list).getByRole('option').querySelector('img.avatar')).not.toBeNull();
  expect(composer).toHaveAttribute('aria-activedescendant', within(list).getByRole('option').id);
  await userEvent.keyboard('{Enter}');
  expect(composer).toHaveTextContent('Thanks @Carla Reyes');
  expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  await userEvent.type(composer, '{Enter}');
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe(`Thanks <@${carla.id}>`);
  });
  const log = await screen.findByRole('feed', { name: 'Messages' });
  expect(await within(log).findByText('@Carla Reyes')).toHaveClass('mention');
});

test('the directory follows the members in a public channel; Escape closes the list', async () => {
  renderChat(`/channels/${general}`);
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, '@tana');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  expect(await within(list).findByRole('option', { name: /Amara Tanaka/ })).toHaveTextContent(
    'not in the channel',
  );
  await userEvent.keyboard('{Escape}');
  expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  expect(composer).toHaveTextContent('@tana');
});

test('@channel and @here render as chips; chips stop where the server stops reading', async () => {
  resetIdentityMock(true);
  const many = Array.from(
    { length: 102 },
    // Colleagues of the mock directory (src/features/people/mocks/people.ts).
    (_, i) => `<@0193a5d0-0000-7000-8000-${(100 + i).toString().padStart(12, '0')}>`,
  );
  const { container } = render(
    <QueryClientProvider client={createQueryClient()}>
      <Markdown id="m1" text={`<@channel> <@here> ${many.join(' ')}`} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('@channel')).toHaveClass('mention', 'is-me');
  expect(screen.getByText('@here')).toHaveClass('mention', 'is-me');
  expect(container.querySelectorAll('.mention')).toHaveLength(2 + 100);
  expect(container.textContent).toContain(many[101]);
});

test('@ offers the whole channel to who may notify it, and sends its token', async () => {
  renderChat(`/channels/${general}`);
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, 'Standup @ch');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  // No member's name starts with "ch", so the whole channel comes first.
  expect(within(list).getAllByRole('option')[0]).toHaveTextContent(
    'channelnotify everyone in the channel',
  );
  await userEvent.keyboard('{Enter}{Enter}');
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe('Standup <@channel>');
  });
});

test('a refused @channel keeps the draft and says why', async () => {
  const { ada } = people();
  const general = state.channels.find((c) => c.name === 'general');
  if (!general) throw new Error('no #general');
  renderChat(`/channels/${general.id}`);
  const composer = await screen.findByLabelText('Message #general');
  // Ada, no admin now and not the owner, in a channel of 21 members.
  ada.role = 'member';
  general.createdBy = mockAccounts()[1]?.id ?? '';
  for (let i = 0; i < 17; i += 1)
    state.members
      .get(general.id)
      ?.add(`0193a5d0-0000-7000-8000-${(100 + i).toString().padStart(12, '0')}`);
  try {
    await userEvent.type(composer, 'all of you <@channel>{Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Only the owners and admins may notify everyone in a channel this large.',
    );
    expect(composer).toHaveTextContent('all of you <@channel>');
  } finally {
    ada.role = 'admin';
  }
});

test('the arrows scroll the active entry into view while the focus stays in the text', async () => {
  const scrolled: string[] = [];
  const spy = vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (
    this: Element,
  ) {
    scrolled.push(this.id);
  });
  try {
    renderChat(`/channels/${general}`);
    const composer = await screen.findByLabelText('Message #general');
    await userEvent.type(composer, '@');
    const list = await screen.findByRole('listbox', { name: 'People to mention' });
    const options = await within(list).findAllByRole('option');
    expect(options.length).toBeGreaterThan(1);
    // No tab stop in the list: Shift+Tab from the text does not land in it.
    for (const option of options) expect(option).toHaveAttribute('tabindex', '-1');
    expect(list).not.toHaveAttribute('tabindex');
    await userEvent.keyboard('{ArrowDown}');
    const second = options[1]?.id ?? '';
    expect(composer).toHaveAttribute('aria-activedescendant', second);
    expect(scrolled.at(-1)).toBe(second);
    expect(composer).toHaveFocus();
    expect(spy).toHaveBeenLastCalledWith({ block: 'nearest' });
  } finally {
    spy.mockRestore();
  }
});

test('a heading with a mention is a paragraph that may hold the mention card', async () => {
  resetIdentityMock(true);
  const { bob } = people();
  const { container } = render(
    <QueryClientProvider client={createQueryClient()}>
      <Markdown id="m1" text={`## Thanks <@${bob.id}>`} />
    </QueryClientProvider>,
  );
  const mention = await screen.findByText('@Bob');
  const heading = mention.closest('.md-heading');
  expect(heading?.tagName).toBe('DIV');
  expect(heading).toHaveAttribute('role', 'paragraph');
  expect(container.querySelector('p, h1, h2, h3, h4, h5, h6')).toBeNull();
});

test('a public channel offers no agent that is no member while the workspace switch is off', async () => {
  state.members.get(general)?.delete(people().carla.id);
  renderChat(`/channels/${general}`);
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, '@re');
  // The directory finds the agents with Carla, who is no member here now,
  // but no mention of an agent that is no member would start (ADR 0040).
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  expect(await within(list).findByRole('option', { name: /Carla Reyes/ })).toHaveTextContent(
    'not in the channel',
  );
  expect(within(list).queryAllByRole('option', { name: /Research|Release/ })).toEqual([]);
});

test('with the workspace switch on a member is offered an outside agent that is no member', async () => {
  mockMentionWithoutMembership(true);
  const { carla } = people();
  state.members.get(general)?.delete(carla.id);
  /** The mention list for "@re" once the directory answered: Carla, who
   * is no member, stands in it then. */
  async function offered() {
    renderChat(`/channels/${general}`);
    await userEvent.type(await screen.findByLabelText('Message #general'), '@re');
    const list = await screen.findByRole('listbox', { name: 'People to mention' });
    await within(list).findByRole('option', { name: /Carla Reyes/ });
    return list;
  }
  expect(
    within(await offered()).getByRole('option', { name: /Research agent/ }),
  ).toBeInTheDocument();
});

test('a guest is offered no agent that is no member, even with the workspace switch on', async () => {
  mockMentionWithoutMembership(true);
  state.members.get(general)?.delete(people().carla.id);
  renderChat(`/channels/${general}`);
  mockMeAs('guest');
  await userEvent.type(await screen.findByLabelText('Message #general'), '@re');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  // Carla Reyes, who is no member, stands in it once the directory
  // answered, as in the member's case above, where the agent stands too.
  await within(list).findByRole('option', { name: /Carla Reyes/ });
  expect(within(list).queryAllByRole('option', { name: /Research|Release/ })).toEqual([]);
});

test('in a direct conversation @ offers the assistants one may ask there, which answer', async () => {
  const { ada, bob } = people();
  const dm = addDirect([ada.id, bob.id]);
  renderChat(`/channels/${dm.id}`);
  const composer = await screen.findByRole('textbox', { name: /^Message/ });
  await userEvent.type(composer, 'Summarize @re');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  const options = await within(list).findAllByRole('option');
  expect(options.map((o) => o.textContent)).toEqual([
    'RHRelease Helperassistant, answers here without joining',
    'RAResearch Aidassistant, answers here without joining',
  ]);
  await userEvent.keyboard('{Enter}{Enter}');
  // The assistant answers in the message's thread, though it is no member,
  // and its reply says what it read there.
  await waitFor(() => {
    const asked = state.messages.find(
      (m) => m.channelId === dm.id && m.markdown.startsWith('Summarize <@'),
    );
    const reply = state.messages.find((m) => asked !== undefined && m.threadRootId === asked.id);
    expect(reply?.readGrant).toEqual({ grant: 'conversation', documents: false });
  });
});
