// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createContext, useContext } from 'react';

import type { Path } from '../editor';

/** The node whose form the panel shows: the trigger (['trigger']) or a
 * step by its path; the list, and the graph beside it, follow it. The
 * ways to add a step at a drop point and to move one to another branch
 * open their dialogs, every drag's way without dragging (WCAG 2.5.7). */
export interface Selection {
  selected: Path;
  /** Selects and, on a phone, opens the form. */
  select: (path: Path) => void;
  /** Selects without opening: the selection follows a change. */
  follow: (path: Path) => void;
  addAt: (list: Path, index: number) => void;
  moveToBranch: (path: Path) => void;
}

export const SelectionContext = createContext<Selection | null>(null);

export function useSelection(): Selection {
  const selection = useContext(SelectionContext);
  if (!selection) throw new Error('useSelection outside the workflow builder');
  return selection;
}

export const samePath = (a: Path, b: Path) => a.join('/') === b.join('/');

/** The index in `list` of the step the selection is or lies within. */
function indexIn(selected: Path, list: Path): number | undefined {
  if (selected.length <= list.length || !list.every((p, i) => selected[i] === p)) return undefined;
  return Number(selected[list.length]);
}

const renumbered = (selected: Path, list: Path, index: number) => [
  ...list,
  index,
  ...selected.slice(list.length + 1),
];

/** The selection once the steps at `a` and `b` of `list` swapped places. */
export function afterSwap(selected: Path, list: Path, a: number, b: number): Path {
  const i = indexIn(selected, list);
  if (i === a) return renumbered(selected, list, b);
  if (i === b) return renumbered(selected, list, a);
  return selected;
}

/** The selection once the step at `index` of `list` was removed: the
 * trigger when it was that step or lay within it, one place up when it
 * came after it. */
export function afterRemoval(selected: Path, list: Path, index: number): Path {
  const i = indexIn(selected, list);
  if (i === undefined || i < index) return selected;
  return i === index ? ['trigger'] : renumbered(selected, list, i - 1);
}
