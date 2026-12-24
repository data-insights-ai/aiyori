// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { addProposalSource } from '../../notify/mocks/proposals';
import { keptOf, state, type Waiting, write, writes } from './state';

// A workflow's first write waits for a person who may post in the data
// set's conversation and read its rows.
const decides = (w: Waiting) => {
  const k = keptOf(w.dataSetId);
  return k !== undefined && writes(k);
};

/** One as listProposals gives it, with its first rows; getProposal gives all. */
const asProposal = (w: Waiting, shown = 10) => ({
  id: w.id,
  kind: 'dataSetWrite' as const,
  proposedBy: w.by,
  channelId: keptOf(w.dataSetId)?.dataSet.channelId ?? '',
  createdAt: w.createdAt,
  decidable: true,
  details: {
    dataSetId: w.dataSetId,
    name: keptOf(w.dataSetId)?.dataSet.name ?? '',
    workflowId: w.workflowId,
    rows: w.rows.slice(0, shown),
    rowCount: w.rows.length,
  },
});

const taken = (id: string) => {
  const w = state.waiting.find((x) => x.id === id);
  state.waiting = state.waiting.filter((x) => x !== w);
  return w;
};

addProposalSource({
  kinds: ['dataSetWrite'],
  list: () => state.waiting.filter(decides).map((w) => asProposal(w)),
  one: (id) => {
    const w = state.waiting.find((x) => x.id === id);
    return w && decides(w) ? asProposal(w, w.rows.length) : undefined;
  },
  accept: (p) => {
    const w = taken(p.id);
    const k = w && keptOf(w.dataSetId);
    if (!k) return { status: 404 };
    write(k, w.rows, w.by);
    return { details: p.details };
  },
  reject: (p) => (taken(p.id) ? undefined : { status: 404 }),
});
