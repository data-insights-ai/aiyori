// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';

import type { SlashCompletion } from '../../../slots';
import { type CompletionList, type ListCaret, listKeys, useActive } from './completionList';

/**
 * The composer's `/` menu as a completion list: while the text is a slash
 * and a command's name, the commands `completion` suggests; taking one
 * replaces the text with `/name ` (`replace`, which puts the caret at its
 * end). Escape closes it until the text changes.
 */
export function useCommandList({
  id,
  value,
  caret,
  replace,
  completion,
}: {
  id: string;
  value: string;
  caret: ListCaret;
  replace: (text: string) => void;
  completion: SlashCompletion | undefined;
}): CompletionList {
  const [dismissed, setDismissed] = useState<string>();
  const [active, setActive] = useActive(caret.typed);
  const focused = caret.at !== undefined;
  const suggestion = focused && dismissed !== value ? completion?.suggest(value) : undefined;
  const items = suggestion?.items ?? [];
  const open = items.length > 0;
  const index = Math.min(active, items.length - 1);
  const take = (i: number) => {
    const item = items[i];
    if (!suggestion || !item) return;
    replace(suggestion.apply(item.value).text);
  };
  return {
    id: `${id}-commands`,
    open,
    label: completion?.label ?? '',
    count: completion?.count(items.length) ?? '',
    options: items.map((c) => ({
      key: c.value,
      label: c.label,
      ...(c.meta ? { meta: c.meta } : {}),
    })),
    index,
    take,
    key: listKeys({
      open,
      length: items.length,
      index,
      setActive,
      take,
      close: () => {
        setDismissed(value);
      },
    }),
  };
}
