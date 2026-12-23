// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Content } from '@tiptap/core';
import { type ComponentProps, type ReactNode, useState } from 'react';

import { type Avatar } from '../../../people/profile';
import type { CaretText } from '../editor';
import { composing } from '../../../../ui/composing';

/** One entry of a message field's completion list. `avatar` (a person's) or
 * `lead` (an emoji) leads it; `meta` follows it. */
interface CompletionOption {
  key: string;
  label: string;
  meta?: string;
  avatar?: ComponentProps<typeof Avatar>;
  lead?: ReactNode;
}

/** A completion list as the message field shows it: mentions, commands or emoji. */
export interface CompletionList {
  id: string;
  open: boolean;
  /** The listbox's name and what the live region says of its size. */
  label: string;
  count: string;
  options: CompletionOption[];
  index: number;
  take: (index: number) => void;
  /** Handles a key of the open list; false leaves it to the field. */
  key: (event: KeyboardEvent) => boolean;
}

/** Where the caret is for the lists: the text before it, and a count of
 * the changes typed, which start a list again at its first entry. */
export interface ListCaret {
  at: CaretText | undefined;
  typed: number;
}

/** The highlighted entry, back at the first one after each change typed. */
export function useActive(typed: number) {
  const [active, setActive] = useState({ typed, index: 0 });
  const index = active.typed === typed ? active.index : 0;
  return [
    index,
    (next: number) => {
      setActive({ typed, index: next });
    },
  ] as const;
}

/** The keys of an open list: arrows move, Enter or Tab takes, Escape closes. */
export function listKeys({
  open,
  length,
  index,
  setActive,
  take,
  close,
}: {
  open: boolean;
  length: number;
  index: number;
  setActive: (index: number) => void;
  take: (index: number) => void;
  close: () => void;
}) {
  const actions: Record<string, (() => void) | undefined> = {
    ArrowDown: () => {
      setActive((index + 1) % length);
    },
    ArrowUp: () => {
      setActive((index - 1 + length) % length);
    },
    Enter: () => {
      take(index);
    },
    Tab: () => {
      take(index);
    },
    Escape: close,
  };
  return (event: KeyboardEvent) => {
    const action = open && !composing(event) ? actions[event.key] : undefined;
    if (!action) return false;
    event.preventDefault();
    event.stopPropagation();
    action();
    return true;
  };
}

/** Where a word to complete starts before the caret, and what it holds. */
interface WordAt {
  start: number;
  query: string;
}

/**
 * A list that completes the word before the caret (`@` mentions, `:`
 * emoji): `find` finds the word, the caller looks up its entries for the
 * query (undefined when there is none, or Escape dismissed it), and
 * `list` builds the completion list from them, where taking an entry
 * writes `content(entry)` over the word, the caret behind it.
 */
export function useWordCompletion(
  caret: ListCaret,
  find: (text: string, caret: number) => WordAt | undefined,
) {
  const [dismissed, setDismissed] = useState<string>();
  const [active, setActive] = useActive(caret.typed);
  const text = caret.at?.before;
  const at = text === undefined ? undefined : find(text, text.length);
  const word = at && caret.at ? `${String(caret.at.block)}:${String(at.start)}` : undefined;
  return {
    query: at && word !== dismissed ? at.query : undefined,
    list<T>({
      id,
      label,
      count,
      entries,
      option,
      content,
      onTaken,
    }: {
      id: string;
      label: string;
      count: string;
      entries: T[];
      option: (entry: T) => CompletionOption;
      content: (entry: T) => Content;
      onTaken?: (entry: T) => void;
    }): CompletionList {
      const open = at !== undefined && word !== dismissed && entries.length > 0;
      const index = Math.min(active, entries.length - 1);
      const take = (i: number) => {
        const entry = entries[i];
        if (entry === undefined || !at || !caret.at || text === undefined) return;
        caret.at.replace(text.length - at.start, content(entry));
        onTaken?.(entry);
      };
      return {
        id,
        open,
        label,
        count,
        options: entries.map(option),
        index,
        take,
        key: listKeys({
          open,
          length: entries.length,
          index,
          setActive,
          take,
          close: () => {
            setDismissed(word);
          },
        }),
      };
    },
  };
}
