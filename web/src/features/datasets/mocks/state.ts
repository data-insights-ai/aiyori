// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockRealtime } from '../../../mocks/realtime';
import { mayPost } from '../../chat/mocks/channelSettings';
import { me, reads, state as chat } from '../../chat/mocks/chatState';
import { mockGroups } from '../../groups/mocks/groups';

type DataSet = components['schemas']['DataSet'];
type Row = components['schemas']['DataSetRow'];
type Cells = components['schemas']['DataSetCells'];
type Policy = components['schemas']['DataSetPolicy'];

export interface Kept {
  /** The data set as the server keeps it, with every field. */
  dataSet: DataSet & Required<Pick<DataSet, 'name' | 'columns' | 'audience'>>;
  rows: Row[];
  /** Who agreed to its tool with these arguments: "person tool arguments". */
  agreed: Set<string>;
}

/** A workflow's first write that waits for a person. */
export interface Waiting {
  id: string;
  dataSetId: string;
  workflowId: string;
  by: string;
  rows: Cells[];
  createdAt: string;
}

const ceilings = { perChannel: 200, rows: 100_000, writesPerMinute: 600 };
export const tools = [
  {
    name: 'google_calendar_list_events',
    description: 'The events of a calendar in a period.',
    group: 'calendar',
    inputSchema: { type: 'object', properties: { from: { type: 'string' } } },
  },
];
const defaults = (): Policy => ({
  version: 0,
  limits: { perChannel: 50, rows: 10_000, writesPerMinute: 60 },
  ceilings,
  tools: [],
});

export const state = { kept: [] as Kept[], waiting: [] as Waiting[], policy: defaults() };

export function resetDataSets() {
  state.kept = [];
  state.waiting = [];
  state.policy = defaults();
}

export const channelOf = (id: string) => chat.channels.find((c) => c.id === id && reads(c));
export const keptOf = (id: string) =>
  state.kept.find((k) => k.dataSet.id === id && channelOf(k.dataSet.channelId));

export const manages = ({ dataSet: d }: Kept) =>
  d.createdBy === me() || channelOf(d.channelId)?.createdBy === me();

/** Whether the caller is among the readers, by the server's rule. */
export function isReader({ dataSet: d }: Kept): boolean {
  if (d.audience !== 'chosen') return true;
  return (
    d.readers?.people.includes(me()) === true ||
    mockGroups().some((g) => d.readers?.groups.includes(g.id) && g.memberIds.includes(me()))
  );
}

export const writes = (k: Kept) => {
  const c = channelOf(k.dataSet.channelId);
  return c !== undefined && mayPost(c) && !c.archived && isReader(k);
};

/** What the caller agrees to: this tool with these arguments. */
export const agreementOf = (d: DataSet) =>
  `${me()} ${d.source?.tool ?? ''} ${JSON.stringify(d.source?.arguments ?? {})}`;

function stateOf(k: Kept): DataSet['state'] {
  if (!isReader(k)) return 'restricted';
  if (k.dataSet.audience !== 'own') return 'ready';
  if (!state.policy.tools.includes(k.dataSet.source?.tool ?? '')) return 'unavailable';
  return k.agreed.has(agreementOf(k.dataSet)) ? 'ready' : 'agree';
}

/** The data set as the caller may see it: to who is not among its readers
 * neither its name nor what is in it. */
export function view(k: Kept): DataSet {
  const { id, channelId, version, audience, readers } = k.dataSet;
  const canManage = manages(k);
  const standing = stateOf(k);
  if (standing !== 'restricted') return { ...k.dataSet, state: standing, canManage };
  return {
    id,
    channelId,
    version,
    state: standing,
    canManage,
    ...(canManage && { audience, ...(readers && { readers }) }),
  };
}

export function changed(d: DataSet) {
  mockRealtime.emit(`channel:${d.channelId}`, {
    type: 'data_set.changed',
    channelId: d.channelId,
    dataSetId: d.id,
  });
}

let written = 0;

/** Writes rows as `by`: one of the key's value replaces the row before. */
export function write(k: Kept, rows: readonly Cells[], by = me()) {
  const key = k.dataSet.keyColumn;
  const writtenAt = new Date().toISOString();
  for (const cells of rows) {
    if (key) k.rows = k.rows.filter((r) => r.cells[key] !== cells[key]);
    written += 1;
    k.rows.unshift({
      id: `0199f2b0-0000-7000-8000-${String(written).padStart(12, '0')}`,
      cells,
      writtenAt,
      writtenBy: by,
    });
  }
  const { failure: _, ...rest } = k.dataSet;
  k.dataSet = { ...rest, writtenAt, rowCount: k.rows.length };
  changed(k.dataSet);
}

/** Adds a data set as if a person had created it. */
export function mockDataSet(
  channelId: string,
  d: Partial<DataSet> & { name: string; columns: DataSet['columns'] & object },
  rows: readonly Cells[] = [],
): Kept {
  const now = new Date().toISOString();
  const kept: Kept = {
    dataSet: {
      id: crypto.randomUUID(),
      channelId,
      state: 'ready',
      version: 1,
      canManage: true,
      audience: 'channel',
      rowCount: 0,
      workflows: [],
      createdBy: me(),
      createdAt: now,
      updatedAt: now,
      ...d,
    },
    rows: [],
    agreed: new Set(),
  };
  state.kept.unshift(kept);
  if (rows.length > 0) write(kept, rows, kept.dataSet.createdBy);
  else changed(kept.dataSet);
  return kept;
}
