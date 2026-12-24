// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A channel made end-to-end encrypted on the mock server, for tests of what
// two people's devices do there.
import { state } from '../chat/mocks/chatState';
import { mockSignInAs } from '../identity/mocks/identity';
import { prfOf } from './crypto/testing';
import { engineOf, forgetEngines } from './engineClient';

export const ada = '0193a5d0-0000-7000-8000-000000000001';
export const bob = '0193a5d0-0000-7000-8000-000000000002';

const channelOf = (id: string) => {
  const c = state.channels.find((x) => x.id === id);
  if (!c) throw new Error('no such channel');
  return c;
};

/** Encrypts a channel, without messages, for each test of a file. */
export function encrypts(channelId: string) {
  let kept: typeof state.messages = [];
  beforeEach(() => {
    kept = state.messages;
    state.messages = kept.filter((m) => m.channelId !== channelId);
    channelOf(channelId).encrypted = true;
  });
  afterEach(() => {
    forgetEngines();
    state.messages = kept;
    channelOf(channelId).encrypted = false;
  });
}

/** Gives Ada and Bob keys and puts both in the channel's group; Ada is
 * signed in. */
export async function bothIn(channelId: string) {
  for (const who of [bob, ada]) {
    mockSignInAs(who);
    await engineOf(who).setUp(prfOf(), 'laptop');
  }
  await engineOf(ada).send(channelId, { text: 'hello', files: [] }, {});
  await engineOf(ada).invite(channelId, bob);
}
