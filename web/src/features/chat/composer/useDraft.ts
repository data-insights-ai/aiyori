// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import type { Transaction } from '@tiptap/pm/state';
import { useEffect, useRef, useState } from 'react';

import { onForgetAccount } from '../../identity';
import { useSendKey } from '../../people/preferences';
import {
  type ComposerContext,
  type ComposerView,
  type Insertion,
  composerActions,
} from '../../slots';
import { rememberNotAsked } from '../answers';
import { useTypingSender } from '../presence';
import type { MessagePriority } from '../priority';
import { useOutgoing, useReplyField } from './outgoing';
import { useEditLast } from './edit';
import { writingOn } from './lazyParts';
import { useTouchLayout } from '../../../ui/media';
import { useChannel } from '..';
import { resetKept, useKeptState } from '../../../ui/keptState';

// What the composers keep for the next message (the time to send later,
// the priority) belongs to the account: signing out drops it. It stays
// apart from the saved draft, which holds the text alone and goes with an
// empty text, while a time or a priority is often chosen before typing.
onForgetAccount(resetKept);

/** The composer's draft: its text (Markdown, mentions as tokens), the
 * message it quotes, where it goes, and what the composer actions add
 * (their views, in the features' order). */
export function useDraft(channelId: string, threadRootId: string | undefined, fieldId: string) {
  const sendKey = useSendKey(useTouchLayout());
  const [text, setText, setDraftText] = useTypedText(channelId, threadRootId);
  const out = useOutgoing(channelId, threadRootId, fieldId);
  const [alsoInChannel, setAlsoInChannel] = useState(false);
  const [priority, setPriority] = usePriority(channelId, threadRootId);
  // The assistants the last message did not ask, for the status line.
  const [unanswered, setUnanswered] = useState<string[]>([]);
  const editLast = useEditLast(channelId, threadRootId);
  // The text field's editor, once it is there (MentionField's onEditor).
  const [editor, setEditor] = useState<Editor>();
  useReplyField(threadRootId, editor);
  const [external, follow] = useSendsOut();
  // The context's callbacks run later, once every action gave its view.
  const late: { views: readonly ComposerView[]; text: string } = { views: [], text };
  const clear = () => {
    setDraftText('');
    setAlsoInChannel(false);
    setPriority(undefined);
    for (const v of late.views) v.onClear?.();
  };
  const context: ComposerContext = {
    channelId,
    threadRootId,
    fieldId,
    text,
    replaceText: setDraftText,
    ...revising(editor, setText, late),
    alsoInChannel,
    priority,
    clear,
    external,
    localCommand: (name) => localIn(late.views, name),
  };
  const { sealed, views } = useViews(context, follow);
  late.views = views;
  const busy = out.busy || views.some((v) => v.busy === true);
  const attachmentIds = views.flatMap((v) => v.attachmentIds ?? []);
  const markdown = withAdded(text, views);
  const instead = insteadOf(views, { text, markdown, files: attachmentIds.length }, !!out.quoting);
  const sendNow = () => {
    if (busy || (markdown.trim() === '' && attachmentIds.length === 0 && !out.quoting)) return;
    // A command's answer is its own; files stay in the draft for the next message.
    if (!out.quoting && views.some((v) => v.intercept?.(text, clear) === true)) return;
    const sent = sentWith(clear, views);
    if (instead.took({ markdown, attachmentIds }, sent)) return;
    const body = {
      markdown,
      attachmentIds,
      ...(threadRootId === undefined ? {} : { threadRootId, alsoInChannel }),
      ...(priority && !sealed ? { priority } : {}),
    };
    out.send(body, (m) => {
      rememberNotAsked(m);
      setUnanswered((m.notAsked ?? []).map((n) => n.assistantId));
      sent();
    });
  };
  const send = useHeldSend(views, sendNow);
  return {
    views,
    sealed,
    files: attachmentIds.length,
    /** How the message leaves: what it quotes, whether it waits, its error. */
    out,
    unanswered,
    busy,
    sendAs: instead.sendAs,
    sendBlocked: instead.why,
    text,
    /** The text with what the actions add (a GIF), as it would be sent. */
    markdown,
    setText,
    editor,
    setEditor,
    alsoInChannel,
    setAlsoInChannel,
    priority,
    setPriority,
    send,
    sendKey,
    onKey: onKeyOf({ text, editor, editLast, sendKey, send }),
  };
}

/** Whether Send sends out of Aiyori (an email), as the views said last:
 * the actions read it before they give their views
 * (ComposerContext.external); `follow` takes it from this render's. */
function useSendsOut() {
  const [external, setExternal] = useState(false);
  const follow = (views: readonly ComposerView[]) => {
    const now = views.some((v) => v.sendAs?.external === true);
    if (now !== external) setExternal(now);
  };
  return [external, follow] as const;
}

/** Sending, after what an action does first (beforeSend): 'hold' keeps
 * the message back, 'later' sends it after the next render, once the
 * action's change of the text is in; without one it goes at once. */
function useHeldSend(views: readonly ComposerView[], now: () => void) {
  const [asked, setAsked] = useState(0);
  const latest = useRef(now);
  useEffect(() => {
    latest.current = now;
  });
  useEffect(() => {
    if (asked > 0) latest.current();
  }, [asked]);
  return () => {
    const first = views.find((v) => v.beforeSend)?.beforeSend?.();
    if (first === 'later') setAsked((n) => n + 1);
    else if (first === undefined) now();
  };
}

/** The command an action runs itself by that name, null while it
 * withholds it. */
function localIn(views: readonly ComposerView[], name: string) {
  return views.find((v) => v.localCommands?.[name] !== undefined)?.localCommands?.[name];
}

/** What each composer action shows. The list of actions is fixed once the
 * app starts, so each action's hooks run in the same order on every
 * render; an end-to-end encrypted channel runs only the actions that hand
 * the server no text (ComposerGate remounts the composer when this
 * changes). `follow` hears the views (useSendsOut). */
function useViews(context: ComposerContext, follow: (views: readonly ComposerView[]) => void) {
  // Sealed unless known to be plain: actions that hand the server text
  // run only in a channel known not to be encrypted (ADR 0006).
  const sealed = useChannel(context.channelId).data?.encrypted !== false;
  const views = composerActions(sealed).map((action) => action(context));
  follow(views);
  return { sealed, views };
}

/** The priority chosen for the next message, kept beyond the composer,
 * which the phone and desk layouts mount anew; a reply takes none (the
 * API refuses it). */
function usePriority(channelId: string, threadRootId: string | undefined) {
  const [chosen, set] = useKeptState<MessagePriority>(
    `priority:${channelId}:${threadRootId ?? ''}`,
  );
  return [threadRootId === undefined ? chosen : undefined, set] as const;
}

/** The draft's text. Writing tells the others that one types (the
 * second setter); clearing the draft and bringing back the saved one (the
 * third) do not. */
function useTypedText(channelId: string, threadRootId: string | undefined) {
  const [text, setDraftText] = useState('');
  const typing = useTypingSender(channelId, threadRootId);
  const setText = (value: string) => {
    setDraftText(value);
    if (value.trim() !== '') typing();
  };
  return [text, setText, setDraftText] as const;
}

/** The text, then what the actions add to it (a chosen GIF), each in a
 * paragraph of its own. */
function withAdded(text: string, views: readonly ComposerView[]) {
  const added = views.flatMap((v) => (v.markdown ? [v.markdown] : []));
  if (added.length === 0) return text;
  return [text.trimEnd(), ...added].filter((part) => part.trim() !== '').join('\n\n');
}

/** After a message was sent or scheduled: the draft empties, then each
 * action hears it (the files go). */
function sentWith(clear: () => void, views: readonly ComposerView[]) {
  return () => {
    clear();
    for (const v of views) v.onSent?.();
  };
}

/** Why Schedule or Send email is off: the draft quotes a message, has
 * what only Aiyori shows (a GIF) for an email, or files without text. */
type BlockedBy = 'quote' | 'added' | 'text';

/** What the action button does instead of sending now (Schedule, Send
 * email), and why a draft with something in it is what that cannot take:
 * a quote, what an action adds (a GIF, which an email would carry as raw
 * Markdown), or files without text (a scheduled message has text);
 * `took` does it, true when there is such a thing. */
function insteadOf(
  views: readonly ComposerView[],
  draft: { text: string; markdown: string; files: number },
  quoting: boolean,
) {
  const sendAs = views.find((v) => v.sendAs)?.sendAs;
  const blank = draft.markdown.trim() === '';
  const added = sendAs?.external === true && draft.markdown !== draft.text;
  const blocked = sendAs !== undefined && (quoting || added || blank);
  const why: BlockedBy | undefined =
    sendAs === undefined
      ? undefined
      : quoting
        ? 'quote'
        : added
          ? 'added'
          : blank && draft.files > 0
            ? 'text'
            : undefined;
  return {
    sendAs,
    why,
    took: (sent: { markdown: string; attachmentIds: string[] }, done: () => void) => {
      if (sendAs && !blocked) sendAs.send(sent, done);
      return sendAs !== undefined;
    },
  };
}

/** Edits the newest own message on the up arrow in an empty text, sends
 * on the person's send key; a plain Enter in a list or code goes on
 * writing there (writingOn). */
function onKeyOf(d: {
  text: string;
  editor: Editor | undefined;
  editLast: () => boolean;
  sendKey: ReturnType<typeof useSendKey>;
  send: () => void;
}) {
  return (event: KeyboardEvent) => {
    const plain = !(event.shiftKey || event.altKey || event.ctrlKey || event.metaKey);
    if (event.key === 'ArrowUp' && plain && d.text === '' && d.editLast()) {
      event.preventDefault();
      return;
    }
    if (!d.sendKey.sends(event)) return;
    if (plain && event.key === 'Enter' && writingOn(d.editor)) return;
    event.preventDefault();
    d.send();
  };
}

/** Replacing the text as one step the person can undo, undoing it, and
 * writing a piece of it as it comes (dictation), in the editor once it
 * is there (else the text alone, as it was at the last render). */
function revising(
  editor: Editor | undefined,
  setText: (text: string) => void,
  late: { text: string },
) {
  return {
    insertion: () => insertionIn(editor, () => late.text, setText),
    revise: (markdown: string) => {
      if (!editor || editor.isDestroyed) {
        setText(markdown);
        return;
      }
      editor.chain().reviseText(markdown).focus('end').run();
    },
    undo: () => {
      editor?.chain().undo().focus('end').run();
    },
  };
}

/** A piece of text at the caret that each `set` replaces: its ends follow
 * every change of the editor's document, its own and the person's
 * typing, so it stays where it began. It stands apart from the text
 * before it by a space. Before the editor is there it goes at the end. */
function insertionIn(
  editor: Editor | undefined,
  text: () => string,
  setText: (text: string) => void,
): Insertion {
  if (!editor || editor.isDestroyed) {
    const before = text();
    const gap = before === '' || /\s$/.test(before) ? '' : ' ';
    return {
      set: (words) => {
        setText(before + (words === '' ? '' : gap + words));
      },
      end: () => undefined,
    };
  }
  let { from, to } = editor.state.selection;
  const follow = ({ transaction }: { transaction: Transaction }) => {
    from = transaction.mapping.map(from, -1);
    to = transaction.mapping.map(to, 1);
  };
  editor.on('transaction', follow);
  const gap = from > 1 && !/^\s?$/.test(editor.state.doc.textBetween(from - 1, from)) ? ' ' : '';
  return {
    set: (words) => {
      if (editor.isDestroyed) return;
      const piece = words === '' ? '' : gap + words;
      editor
        .chain()
        .command(({ tr }) => {
          tr.insertText(piece, from, to);
          return true;
        })
        .run();
    },
    end: () => {
      editor.off('transaction', follow);
    },
  };
}
