// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import i18next from 'i18next';

import type { Language } from '../../../i18n/i18n';
import { addChannel, addMessage } from '../../chat/mocks/chatState';
import { resetPreferencesMock } from '../../people/mocks/preferences';
import { renderChat } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { researchAgent } from '../mocks/agents';

afterEach(async () => {
  await i18next.changeLanguage('en');
});

/** A channel where the outside agent answered Ada's question without
 * being a member, with the grant its call read; a member's reply beside
 * it carries none. */
function answered() {
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock accounts');
  const c = addChannel('research', ada.id, [ada.id]);
  const asked = addMessage(c.id, ada.id, 'What changed?');
  const reply = addMessage(c.id, researchAgent.id, 'Three things changed.', {
    threadRootId: asked.id,
    alsoInChannel: true,
  });
  reply.readGrant = { grant: 'thread', documents: true };
  addMessage(c.id, ada.id, 'Thanks.');
  return c;
}

test.each([
  ['en', 'Read: The thread, with its documents'],
  ['de', 'Gelesen: Den Thread, samt Dokumenten'],
  ['es', 'Leído: El hilo, con sus documentos'],
])('in %s an answer without membership names the grant its call read', async (language, line) => {
  // The person's language, which the signed-in frame applies.
  resetPreferencesMock({ language: language as Language });
  const c = answered();
  renderChat(`/channels/${c.id}`);
  expect(await screen.findByText('Three things changed.')).toBeInTheDocument();
  // Once, on the agent's reply alone: Ada's messages carry no grant.
  expect(await screen.findAllByText(line)).toHaveLength(1);
});
