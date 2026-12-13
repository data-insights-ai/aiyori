// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Editor, Extension } from '@tiptap/core';
import Image from '@tiptap/extension-image';
import { TaskItem, TaskList } from '@tiptap/extension-list';
import { TableKit } from '@tiptap/extension-table';
import { Placeholder } from '@tiptap/extensions';
import { closeHistory } from '@tiptap/pm/history';
import type { Node } from '@tiptap/pm/model';
import type { EditorView } from '@tiptap/pm/view';
import { useEditor } from '@tiptap/react';
import CodeBlock from '@tiptap/extension-code-block';
import StarterKit from '@tiptap/starter-kit';
import { useEffect, useLayoutEffect, useState } from 'react';

import { type CaretText, Completion } from './completion';
import { LineStarts } from './lineStarts';
import { Mention } from './mention';
import { MessageLink, MessageMarkdown, markdownOf } from './messageMarkdown';
import { markdownTables } from './pastedTables';
import { withEmptyLines } from '../../markdown';
import './editor.css';
import '../../chat.css';
import '../composer.css';

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    messageKeys: {
      /** Replaces the text as one step the person can undo; here, in the
       * editor's chunk, so the composer needs none of the editor first. */
      reviseText: (markdown: string) => ReturnType;
    };
  }
}

/** What the message field's editor works with: the Markdown it shows and
 * reports, and what its completion lists and keys do. */
export interface MessageEditorProps {
  value: string;
  onChange: (markdown: string) => void;
  /** A key first, for an open list and then the field (sending): true
   * when it was taken. */
  onKey: (event: KeyboardEvent) => boolean;
  /** The name a mention's id reads as (Mention). */
  nameOf: (id: string) => string | undefined;
  /** Mod+K: asks for a link's address (the format bar's link form). */
  onLink?: () => void;
  placeholder?: string | undefined;
  /** The editor element's attributes: its id, role, name and the list it
   * controls. */
  attributes: Record<string, string>;
}

/**
 * The message field's editor (Tiptap on ProseMirror): it formats as one
 * writes, `**bold**` turns bold, `- ` starts a list, `# ` a heading, and
 * keeps the message as Markdown, the format a message is sent and stored
 * in. A new value from outside (a sent message clearing it, a draft coming
 * back, a command taken) replaces its content; what it reports itself
 * does not. Pasted plain text is read as Markdown. Returns the editor and
 * the text at the caret, for the completion lists.
 */
export function useMessageEditor(p: MessageEditorProps) {
  const [latest] = useState(() => new Latest(p));
  useLayoutEffect(() => {
    latest.update(p);
  });
  const [caret, setCaret] = useState<{ at: CaretText | undefined; typed: number }>({
    at: undefined,
    typed: 0,
  });
  // The options stay the same object: new ones would reset the view as
  // one types. What changes is read through latest.
  const [options] = useState(() => ({
    extensions: messageExtensions({
      placeholder: () => latest.props.placeholder ?? '',
      nameOf: (id) => latest.props.nameOf(id),
      onCaret: (at, typed) => {
        setCaret((c) => ({ at, typed: typed ? c.typed + 1 : c.typed }));
      },
      onKey: (event) => latest.props.onKey(event),
      onLink: () => latest.props.onLink?.(),
    }),
    // The Markdown extension reads the first content before its parsing is
    // a message's (MessageMarkdown), so it gets that content as it reads it.
    content: withEmptyLines(p.value),
    contentType: 'markdown' as const,
    immediatelyRender: true as const,
    // The base rules come from editor.css: the CSP refuses inline <style>.
    injectCSS: false,
    editorProps: {
      attributes: () => latest.props.attributes,
      handlePaste: (view: EditorView, event: ClipboardEvent): boolean =>
        pasteMarkdown(view, event, latest.editor),
    },
    onCreate: ({ editor: e }: { editor: Editor }) => {
      latest.editor = e;
    },
    onUpdate: ({ editor: e }: { editor: Editor }) => {
      const markdown = markdownOf(e);
      latest.reported.push(markdown);
      latest.props.onChange(markdown);
    },
  }));
  const editor: Editor = useEditor(options);
  // The placeholder and the attributes are read on a transaction; a change
  // of them alone (a reply turned into an email) needs one to show.
  const look = JSON.stringify([p.placeholder, p.attributes]);
  useEffect(() => {
    if (editor.isDestroyed) return;
    editor.view.dispatch(editor.state.tr.setMeta('addToHistory', false));
  }, [editor, look]);
  useEffect(() => {
    if (latest.seen(p.value)) return;
    editor.commands.setContent(p.value, { contentType: 'markdown', emitUpdate: false });
  }, [editor, latest, p.value]);
  return { editor, caret: caret.at, typed: caret.typed };
}

/** What the editor's callbacks read, which outlive a render: the field's
 * newest props, the editor, and what it reported that the field may not
 * have rendered yet. */
class Latest {
  editor: Editor | undefined;
  reported: string[];
  constructor(public props: MessageEditorProps) {
    this.reported = [props.value];
  }

  update(props: MessageEditorProps) {
    this.props = props;
  }

  /** Whether a value the field renders is one the editor reported, and
   * so no change from outside; forgets what came before it. */
  seen(value: string): boolean {
    const at = this.reported.lastIndexOf(value);
    this.reported = at >= 0 ? this.reported.slice(at) : [value];
    return at >= 0;
  }
}

/** The keys the chat apps share beyond the editor's own (Mod+B, I, E):
 * Mod+Shift+X strikes through, as in Slack; Mod+K asks for a link while
 * text is selected and is otherwise left to the app's Jump to; Mod+Shift+U,
 * Slack's, asks for one always;
 * Alt+F10 moves into the format bar while it shows (FormatBubble), as in
 * the editors that follow the ARIA practices. */
const MessageKeys = Extension.create<{ onLink: () => void }>({
  name: 'messageKeys',
  addOptions: () => ({ onLink: () => undefined }),
  addCommands: () => ({
    reviseText:
      (markdown) =>
      ({ tr, commands }) => {
        // A step of its own in the undo history, never merged with typing.
        closeHistory(tr);
        return commands.setContent(markdown, { contentType: 'markdown' });
      },
  }),
  addKeyboardShortcuts() {
    return {
      'Mod-Shift-x': () => this.editor.commands.toggleStrike(),
      'Mod-k': () => {
        if (this.editor.state.selection.empty) return false;
        this.options.onLink();
        return true;
      },
      'Mod-Shift-u': () => {
        this.options.onLink();
        return true;
      },
      'Alt-F10': () => {
        const first = this.editor.view.dom
          .closest('.mention-field')
          ?.querySelector<HTMLElement>('[role="toolbar"] button');
        first?.focus();
        return first !== undefined && first !== null;
      },
    };
  },
});

/** The editor's extensions: what a message can hold (the Markdown a
 * message shows, but underline, which Markdown has not), mentions, the
 * completion lists, the keys, and Markdown in and out. What one types as
 * Markdown formats at once (the extensions' input rules): `**bold**`,
 * `*italic*`, `~~strike~~`, `` `code` ``, `[text](url)`, and at a line's
 * start `#` to `###`, `- `, `1. `, `> `, ```````, `---` and `[ ] `, also after a
 * line break (LineStarts). */
export function messageExtensions(o: {
  placeholder: () => string;
  nameOf: (id: string) => string | undefined;
  onCaret: (at: CaretText | undefined, typed: boolean) => void;
  onKey: (event: KeyboardEvent) => boolean;
  onLink: () => void;
}) {
  return [
    // A message's own classes, so the text looks as it will when sent.
    StarterKit.configure({
      link: false,
      underline: false,
      code: { HTMLAttributes: { class: 'md-code' } },
      codeBlock: false,
      heading: { HTMLAttributes: { class: 'md-heading' } },
    }),
    FencedCodeBlock,
    MessageLink,
    TaskList,
    TaskItem.configure({ nested: true }),
    TableKit,
    Image,
    Placeholder.configure({ placeholder: o.placeholder }),
    MessageMarkdown,
    Mention.configure({ nameOf: o.nameOf }),
    Completion.configure({ onCaret: o.onCaret, onKey: o.onKey }),
    MessageKeys.configure({ onLink: o.onLink }),
    LineStarts,
  ];
}

/** Pastes plain text as Markdown, as a message is written; text pasted
 * into code, what the editor copied itself, and an address pasted over
 * selected text, which links it (MessageLink), the editor pastes as usual.
 * A table drawn in the text (markdownTables) is pasted as a Markdown table
 * in a step of its own, so Undo gives back the text as it was pasted. */
function pasteMarkdown(view: EditorView, event: ClipboardEvent, editor: Editor | undefined) {
  const data = event.clipboardData;
  const text = data?.getData('text/plain') ?? '';
  if (!editor || text === '' || data?.getData('text/html').includes('data-pm-slice')) return false;
  if (view.state.selection.$from.parent.type.spec.code) return false;
  if (!view.state.selection.empty && /^https?:\/\/\S+$/.test(text.trim())) return false;
  const tables = markdownTables(text);
  const before = view.state.doc;
  const pasted = editor.commands.insertContent(text, { contentType: 'markdown' });
  if (pasted && tables !== text) convertTables(view, editor, before, tables);
  return pasted;
}

/** Replaces the text just pasted (what changed since `before`) by its
 * tables, after closing the paste's undo step. Pasted in a table's cell,
 * the tables go after that table: a table in a cell has no Markdown. */
function convertTables(view: EditorView, editor: Editor, before: Node, tables: string) {
  const after = view.state.doc;
  const from = before.content.findDiffStart(after.content);
  const to = before.content.findDiffEnd(after.content)?.b;
  if (from === null || to === undefined) return;
  const range = { from, to: Math.max(from, to) };
  view.dispatch(closeHistory(view.state.tr));
  const $from = view.state.doc.resolve(from);
  const depth = Array.from({ length: $from.depth }, (_, d) => $from.depth - d).find(
    (d) => $from.node(d).type.spec.tableRole === 'table',
  );
  const markdown = { contentType: 'markdown' as const };
  if (depth === undefined) {
    editor.commands.insertContentAt(range, tables, markdown);
    return;
  }
  editor.chain().insertContentAt($from.after(depth), tables, markdown).deleteRange(range).run();
}

/** A code block whose fence is longer than any run of backticks in it, at
 * least three, as CommonMark asks: tiptap writes three, so a block that
 * shows Markdown with its own fences (a README) ended at the first. */
const FencedCodeBlock = CodeBlock.extend({
  renderMarkdown: (node, h) => {
    const text = node.content ? h.renderChildren(node.content) : '';
    const longest = Math.max(0, ...(text.match(/`+/g) ?? []).map((run) => run.length));
    const fence = '`'.repeat(Math.max(3, longest + 1));
    const language = typeof node.attrs?.language === 'string' ? node.attrs.language : '';
    return `${fence}${language}\n${text}\n${fence}`;
  },
});
