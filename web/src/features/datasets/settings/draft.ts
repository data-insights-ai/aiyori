// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type {
  DataSet,
  DataSetAudience,
  DataSetChange,
  DataSetColumn,
  DataSetSource,
  NewDataSet,
} from '../queries';

/** What the dialog of a data set holds while a person edits it. */
export interface Draft {
  name: string;
  columns: DataSetColumn[];
  /** The key column; '' for none. */
  keyColumn: string;
  audience: DataSetAudience;
  people: string[];
  groups: string[];
  tool: string;
  /** The tool's arguments as the JSON typed. */
  args: string;
  rowsField: string;
}

export const emptyDraft: Draft = {
  name: '',
  columns: [{ name: '', type: 'text' }],
  keyColumn: '',
  audience: 'channel',
  people: [],
  groups: [],
  tool: '',
  args: '{}',
  rowsField: '',
};

export const draftOf = (d: DataSet): Draft => ({
  name: d.name ?? '',
  columns: d.columns ?? [],
  keyColumn: d.keyColumn ?? '',
  audience: d.audience ?? 'channel',
  people: d.readers?.people ?? [],
  groups: d.readers?.groups ?? [],
  tool: d.source?.tool ?? '',
  args: JSON.stringify(d.source?.arguments ?? {}, null, 2),
  rowsField: d.source?.rowsField ?? '',
});

/** The arguments typed, when they are a JSON object. */
export function argumentsOf(args: string): Record<string, unknown> | undefined {
  try {
    const v: unknown = JSON.parse(args);
    return v !== null && typeof v === 'object' && !Array.isArray(v)
      ? (v as Record<string, unknown>)
      : undefined;
  } catch {
    return undefined;
  }
}

const columnName = /^[A-Za-z0-9_-]{1,64}$/;

/** Whether a column's name is one the server takes: its letters, and no
 * other column's. */
export const columnFits = (columns: readonly DataSetColumn[], i: number) => {
  const name = columns[i]?.name ?? '';
  return columnName.test(name) && columns.findIndex((c) => c.name === name) === i;
};

/** Whether the draft can be saved. A manager who may not read the data set
 * is not told its name and columns, and changes only who sees it. */
export function complete(d: Draft, hidden: boolean): boolean {
  const named = d.name.trim() !== '' && d.columns.every((_, i) => columnFits(d.columns, i));
  const sourced = d.audience !== 'own' || (d.tool !== '' && argumentsOf(d.args) !== undefined);
  const chosen = d.audience !== 'chosen' || d.people.length + d.groups.length > 0;
  return (hidden || named) && sourced && chosen;
}

const sourceOf = (d: Draft): DataSetSource => ({
  tool: d.tool,
  arguments: argumentsOf(d.args) ?? {},
  ...(d.rowsField.trim() !== '' && { rowsField: d.rowsField.trim() }),
});

const seenBy = (d: Draft) => ({
  audience: d.audience,
  ...(d.audience === 'chosen' && { readers: { people: d.people, groups: d.groups } }),
  ...(d.audience === 'own' && { source: sourceOf(d) }),
});

/** The new data set a draft makes. */
export const newOf = (d: Draft): NewDataSet => ({
  name: d.name.trim(),
  columns: d.columns,
  ...(d.keyColumn !== '' && d.audience !== 'own' && { keyColumn: d.keyColumn }),
  ...seenBy(d),
});

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** What a draft changes of a data set: only what differs, so that a save
 * of the name leaves the readers and their agreements alone. */
export function changeOf(d: Draft, stored: DataSet): DataSetChange {
  const before = draftOf(stored);
  return {
    version: stored.version,
    ...(d.name.trim() !== before.name && { name: d.name.trim() }),
    ...(!same(d.columns, before.columns) && { columns: d.columns }),
    ...(d.keyColumn !== before.keyColumn && { keyColumn: d.keyColumn }),
    ...(!same(seenBy(d), seenBy(before)) && seenBy(d)),
  };
}

/** What a save does to the rows there are: `dropped` when none may stay,
 * `widened` when more people see them, so others' rows go. */
export function effectOn(d: Draft, stored: DataSet): 'dropped' | 'widened' | undefined {
  const before = draftOf(stored);
  if (before.audience === 'own') return undefined;
  if (d.audience === 'own') return 'dropped';
  if (before.audience === 'channel') return undefined;
  if (d.audience === 'channel') return 'widened';
  const more =
    d.people.some((p) => !before.people.includes(p)) ||
    d.groups.some((g) => !before.groups.includes(g));
  return more ? 'widened' : undefined;
}
