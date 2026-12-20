// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';
import { addProposalSource } from '../../notify/mocks/proposals';
import { change, recordable, remove, state } from './memory';

type Entry = components['schemas']['ChannelEntry'];

// The proposals of the record that wait for the caller: a person of the
// channel decides them; automation's in effect wait no more, yet are
// still confirmed or undone this way, as on the server.
const decides = (e: Entry) => e.state === 'proposed' && recordable(e.channelId);

const asProposal = (e: Entry) => ({
  id: e.id,
  kind: 'recordEntry',
  proposedBy: e.proposedBy ?? me(),
  channelId: e.channelId,
  ...(e.messageId ? { messageId: e.messageId } : {}),
  createdAt: e.createdAt,
  decidable: true,
  details: e as unknown as Record<string, unknown>,
});

addProposalSource({
  kinds: ['recordEntry'],
  list: () => state.entries.filter((e) => decides(e) && !e.inEffect).map(asProposal),
  one: (id) => {
    const e = state.entries.find((x) => x.id === id);
    return e && decides(e) ? asProposal(e) : undefined;
  },
  accept: (p, edits) => {
    const out = change(p.id, edits ?? {}, true);
    return typeof out === 'number'
      ? { status: out }
      : { details: out as unknown as Record<string, unknown> };
  },
  reject: (p) => (remove(p.id) ? undefined : { status: 404 }),
});
