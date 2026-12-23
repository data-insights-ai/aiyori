// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { EditorContent } from '@tiptap/react';
import { useEffect } from 'react';

import type { SlashCompletion } from '../../../slots';
import type { CompletionList, ListCaret } from './completionList';
import { OptionList, useListAttributes, useMentionList, useMentionNames } from './MentionList';
import { useMessageEditor } from '../editor';
import { FormatBubble, useLinkForm } from '../format';
import { useCommandList } from './useCommandList';
import { useEmojiList } from './useEmojiList';
import '../composer.css';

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
