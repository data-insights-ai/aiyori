// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { type CSSProperties, useLayoutEffect } from 'react';
import { useTranslation } from 'react-i18next';

import { type CompletionList, type ListCaret, useWordCompletion } from './completionList';
import { groupToken, isBroadcast, isGroup, mentionAt } from '../../markdown';
import { useMentionCandidates } from './useMentionCandidates';
import { Avatar } from '../../../people/profile';
import { avatarOf, useNameLookup } from '../../../people/directory';
import { useKnownGroups } from '../..';
import './completion.css';

/** Ties the editor to the open list (aria-controls, aria-activedescendant). */
export function useListAttributes(editor: Editor, list: CompletionList) {
  const active = list.open ? `${list.id}-${String(list.index)}` : undefined;
  const controls = list.open ? list.id : undefined;
  useLayoutEffect(() => {
    // The view may be away for a moment (a Suspense boundary hiding the
    // field, React's development remount): it gets them when it mounts.
    const set = () => {
      const dom = editor.view.dom;
      for (const [name, v] of [
        ['aria-controls', controls],
        ['aria-activedescendant', active],
      ] as const) {
        if (v === undefined) dom.removeAttribute(name);
        else dom.setAttribute(name, v);
      }
    };
    if (editor.isInitialized && !editor.isDestroyed) set();
    editor.on('mount', set);
    return () => {
      editor.off('mount', set);
    };
  }, [editor, controls, active]);
}

/** The entries. The focus stays in the text, which moves through them
 * (aria-activedescendant); in a list longer than its room the active one
 * scrolls into view. The options take the focus only by script, never by
 * Tab, which leaves a scrolling list without a tab stop that would close
 * it (axe's scrollable-region-focusable accepts such options). */
export function OptionList({
  list,
  style,
}: {
  list: CompletionList;
  /** Where it stands, unless above the field. */
  style?: CSSProperties | undefined;
}) {
  const active = `${list.id}-${String(list.index)}`;
  useLayoutEffect(() => {
    document.getElementById(active)?.scrollIntoView({ block: 'nearest' });
  }, [active]);
  return (
    <ul id={list.id} role="listbox" aria-label={list.label} className="mention-list" style={style}>
      {list.options.map((o, i) => (
        <li
          key={o.key}
          id={`${list.id}-${String(i)}`}
          role="option"
          tabIndex={-1}
          aria-selected={i === list.index}
          className="mention-option"
          onMouseDown={(event) => {
            // The text keeps focus, so the caret stays where the entry goes.
            event.preventDefault();
            list.take(i);
          }}
        >
          {o.avatar !== undefined && <Avatar {...o.avatar} />}
          {o.lead}
          <span>{o.label}</span>
          {o.meta && <span className="mention-meta">{o.meta}</span>}
        </li>
      ))}
    </ul>
  );
}

/** What a mention's id reads as in the editor: a person's name, a group's
 * handle, `channel` or `here`; undefined for someone unknown. */
export function useMentionNames() {
  const personName = useNameLookup();
  const groups = useKnownGroups();
  return (id: string) => {
    if (isBroadcast(id)) return id;
    if (isGroup(id)) return groups?.find((g) => groupToken(g.id) === id)?.handle;
    return personName(id);
  };
}

/** The mention list: the people for the word at the caret, the
 * highlighted one, and what a key or a choice does. Taking one writes a
 * mention (shown as `@Name`, sent as its token) and a space. */
export function useMentionList({
  id,
  channelId,
  caret,
}: {
  id: string;
  channelId: string;
  caret: ListCaret;
}): CompletionList {
  const { t } = useTranslation();
  const word = useWordCompletion(caret, mentionAt);
  const people = useMentionCandidates(channelId, word.query);
  return word.list({
    id: `${id}-mentions`,
    label: t('chat.mention.list'),
    count: t('chat.mention.count', { count: people.length }),
    entries: people,
    option: (p) => ({
      key: p.id,
      label: p.name,
      avatar: p.person ? avatarOf(p.person) : { name: p.name },
      ...(p.note ? { meta: p.note } : {}),
    }),
    content: (p) => [
      { type: 'mention', attrs: { id: p.id, name: p.name } },
      { type: 'text', text: ' ' },
    ],
  });
}
