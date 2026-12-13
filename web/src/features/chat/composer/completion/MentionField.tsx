// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { EditorContent } from '@tiptap/react';
import { useEffect, useLayoutEffect } from 'react';
import { useTranslation } from 'react-i18next';

import type { SlashCompletion } from '../../../slots';
import { type CompletionList, type ListCaret, useWordCompletion } from './completionList';
import { useMessageEditor } from '../editor';
import { FormatBubble, useLinkForm } from '../format';
import { groupToken, isBroadcast, isGroup, mentionAt } from '../../markdown';
import { useCommandList } from './useCommandList';
import { useEmojiList } from './useEmojiList';
import { useMentionCandidates } from './useMentionCandidates';
import { Avatar } from '../../../people/profile';
import { avatarOf, useNameLookup } from '../../../people/directory';
import { useKnownGroups } from '../..';
import '../composer.css';
import './completion.css';

/**
 * A message's text field, an editor that formats as one writes and keeps
 * the message as Markdown (useMessageEditor). It completes `@` mentions,
 * in a composer `/` commands (`commands`), and `:` emoji: typing `@` opens
 * a list of people for the word at the caret (useMentionCandidates),
 * typing `/` and a name the commands that start with it, `:` and two
 * letters the emoji (useEmojiList); arrows move in the list, Enter or Tab
 * takes an entry, Escape closes it. Focus stays in the text, a multi-line
 * textbox: the list is tied to it by aria-controls and
 * aria-activedescendant, and a live region says how many entries it holds.
 * The list opens upwards, above a composer at the bottom of the page.
 * Other keys go to `onKeyDown`, so a composer sends on Enter; `onEditor`
 * gets the editor. Selected text shows the format bar (FormatBubble).
 */
export function MentionField({
  id,
  channelId,
  label,
  value,
  onChange,
  onKeyDown,
  onEditor,
  commands,
  placeholder,
  rows,
}: {
  id: string;
  channelId: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  onKeyDown?: (event: KeyboardEvent) => void;
  onEditor?: (editor: Editor) => void;
  commands?: SlashCompletion | undefined;
  placeholder?: string;
  /** The lines it shows at least; it grows with its text, to the cap in styles.css. */
  rows: number;
}) {
  const nameOf = useMentionNames();
  const keys: { list?: CompletionList } = {};
  const link = useLinkForm();
  const attributes = {
    id,
    role: 'textbox',
    'aria-multiline': 'true',
    'aria-label': label,
    'aria-autocomplete': 'list',
    ...(placeholder === undefined ? {} : { 'aria-placeholder': placeholder }),
    class: 'di-control message-editor md',
    style: `--message-rows: ${String(rows)}`,
    spellcheck: 'true',
  };
  const field = useMessageEditor({
    value,
    onChange,
    nameOf,
    placeholder,
    attributes,
    onLink: link.ask,
    onKey: (event) => {
      if (keys.list?.open && keys.list.key(event)) return true;
      onKeyDown?.(event);
      return event.defaultPrevented;
    },
  });
  const caret: ListCaret = { at: field.caret, typed: field.typed };
  const mentions = useMentionList({ id, channelId, caret });
  const slash = useCommandList({
    id,
    value,
    caret,
    completion: commands,
    replace: (text) => {
      field.editor.chain().setContent(text, { contentType: 'markdown' }).focus('end').run();
    },
  });
  const emoji = useEmojiList({ id, caret });
  const list = slash.open ? slash : emoji.open ? emoji : mentions;
  keys.list = list;
  useListAttributes(field.editor, list);
  useEffect(() => {
    onEditor?.(field.editor);
  }, [field.editor, onEditor]);
  return (
    <div className="mention-field di-field">
      {list.open && <OptionList list={list} />}
      <EditorContent editor={field.editor} />
      <FormatBubble editor={field.editor} link={link} />
      <span className="sr-only" role="status">
        {list.open ? list.count : ''}
      </span>
    </div>
  );
}

/** Ties the editor to the open list (aria-controls, aria-activedescendant). */
function useListAttributes(editor: Editor, list: CompletionList) {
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
function OptionList({ list }: { list: CompletionList }) {
  const active = `${list.id}-${String(list.index)}`;
  useLayoutEffect(() => {
    document.getElementById(active)?.scrollIntoView({ block: 'nearest' });
  }, [active]);
  return (
    <ul id={list.id} role="listbox" aria-label={list.label} className="mention-list">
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
function useMentionNames() {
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
function useMentionList({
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
