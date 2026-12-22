// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import type { Transaction } from '@tiptap/pm/state';
import { useState } from 'react';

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
import { useEditLast } from './edit';
import { writingOn } from './lazyParts';
import {
  insteadOf,
  removeText,
  useHeldSend,
  useKeptText,
  useOutgoing,
  useReplyField,
  useUnknownCommand,
} from './sending';
import { useTouchLayout } from '../../../ui/media';
import { composerPlace } from '../actions';
import { useChannel } from '..';
import { readKept, resetKept, useKeptState, writeKept } from '../../../ui/keptState';

// What the composers keep for the next message (the text, its files, the
// time to send later, the priority) belongs to the account: signing out
// drops it. It stays apart from the saved draft, which holds the text
// alone and goes with an empty text, while a time or a priority is often
// chosen before typing.
onForgetAccount(resetKept);

interface DraftOf {
  channelId: string;
  threadRootId: string | undefined;
  fieldId: string;
  /** What the place is called. */
  name: string;
}

/** The composer's draft: its text (Markdown, mentions as tokens), the
 * message it quotes, where it goes, and what the composer actions add
 * (their views, in the features' order). */
export function useDraft(p: DraftOf) {
  const { channelId, threadRootId, fieldId } = p;
  const place = composerPlace(channelId, threadRootId);
  const sendKey = useSendKey(useTouchLayout());
  const [text, setText, setDraftText] = useTypedText(channelId, threadRootId);
  const out = useOutgoing(p);
  const [alsoInChannel = false, setAlsoInChannel] = useKeptState<boolean>(`also:${place}`);
  const [priority, setPriority] = usePriority(place, threadRootId);
  const editLast = useEditLast(channelId, threadRootId, fieldId);
  // The text field's editor, once it is there (MentionField's onEditor).
  const [editor, setEditor] = useState<Editor>();
  useReplyField(threadRootId, editor);
  const [external, follow] = useSendsOut();
  // The context's callbacks run later, once every action gave its view.
  const late: { views: readonly ComposerView[]; text: string } = { views: [], text };
  const reset = () => {
    setAlsoInChannel(undefined);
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
    external,
    localCommand: (name) => localIn(late.views, name),
    sending: out.sending,
    kept: out.kept,
  };
  const { sealed, views } = useViews(context, follow);
  late.views = views;
  const busy = views.some((v) => v.busy === true);
  const attachmentIds = views.flatMap((v) => v.attachmentIds ?? []);
  const markdown = withAdded(text, views);
  const instead = insteadOf(views, { text, markdown, files: attachmentIds.length }, !!out.quoting);
  const { send, unknown, unanswered } = useSending({
    place,
    threadRootId,
    text,
    markdown,
    attachmentIds,
    alsoInChannel,
    // An encrypted message takes none: the server would read it.
    priority: sealed ? undefined : priority,
    views,
    instead,
    out,
    busy,
    setDraftText,
    reset,
  });
  return {
    /** The question before a text that looks like a command goes out. */
    unknown,
    views,
    sealed,
    files: attachmentIds.length,
    /** How the message leaves: what it quotes, whether it waits, its error. */
    out,
    unanswered,
    busy,
    sendAs: instead.sendAs,
    sending: out.sending,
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

/** How the draft leaves as it stands now: an action may run it (a
 * command), send it instead or hold it back, and what looks like a
 * command that nothing ran is asked about first. */
function useSending(d: {
  place: string;
  threadRootId: string | undefined;
  text: string;
  markdown: string;
  attachmentIds: string[];
  alsoInChannel: boolean;
  priority: MessagePriority | undefined;
  views: readonly ComposerView[];
  instead: ReturnType<typeof insteadOf>;
  out: ReturnType<typeof useOutgoing>;
  busy: boolean;
  setDraftText: (text: string) => void;
  /** Forgets what was chosen for the message besides its text. */
  reset: () => void;
}) {
  const { markdown, attachmentIds, threadRootId, alsoInChannel, priority, out } = d;
  const { sendAs, blocked } = d.instead;
  // The assistants the last message did not ask, for the status line.
  const [unanswered, setUnanswered] = useState<string[]>([]);
  const unknown = useUnknownCommand(d.text);
  const empty = markdown.trim() === '' && attachmentIds.length === 0 && !out.quoting;
  const post = () => {
    // The draft empties as the message leaves, so what is written while it
    // is on its way is the next one's.
    const giveBack = restoring(d.place, { alsoInChannel, priority }, d.views);
    const message = { text: d.text, giveBack };
    d.setDraftText('');
    d.reset();
    for (const v of d.views) v.onSent?.();
    if (sendAs) {
      out.run({ ...message, deliver: () => sendAs.send({ markdown, attachmentIds }) });
      return;
    }
    const body = {
      markdown,
      attachmentIds,
      ...(threadRootId === undefined ? {} : { threadRootId, alsoInChannel }),
      ...(priority ? { priority } : {}),
    };
    out.post(body, message, (m) => {
      rememberNotAsked(m);
      setUnanswered((m.notAsked ?? []).map((n) => n.agentId));
    });
  };
  // Takes a command that ran out of the draft.
  const ran = () => {
    removeText(d.place, d.text);
    d.reset();
  };
  const sendNow = () => {
    if (d.busy || empty) return;
    // A command's answer is its own; files stay in the draft for the next message.
    if (!out.quoting && d.views.some((v) => v.intercept?.(d.text, ran) === true)) return;
    if (blocked || (!sendAs?.external && unknown.ask())) return;
    post();
  };
  return {
    send: useHeldSend(d.views, sendNow),
    unanswered,
    /** The question before a text that looks like a command goes out. */
    unknown: {
      ...unknown,
      send: () => {
        unknown.close();
        post();
      },
    },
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
function usePriority(place: string, threadRootId: string | undefined) {
  const [chosen, set] = useKeptState<MessagePriority>(priorityKey(place));
  return [threadRootId === undefined ? chosen : undefined, set] as const;
}

const priorityKey = (place: string) => `priority:${place}`;

/** What gives back what a message took besides its text, should it not be
 * sent: whether it went to the channel too, its priority unless another
 * is chosen since, and what the actions added. */
function restoring(
  place: string,
  was: { alsoInChannel: boolean; priority: MessagePriority | undefined },
  views: readonly ComposerView[],
) {
  const restores = views.flatMap((v) => (v.restore ? [v.restore()] : []));
  return () => {
    if (was.alsoInChannel) writeKept(`also:${place}`, true);
    if (was.priority && readKept(priorityKey(place)) === undefined)
      writeKept(priorityKey(place), was.priority);
    for (const restore of restores) restore();
  };
}

/** The draft's text. Writing tells the others that one types (the
 * second setter); clearing the draft and bringing back the saved one (the
 * third) do not. */
function useTypedText(channelId: string, threadRootId: string | undefined) {
  const [text, setDraftText] = useKeptText(composerPlace(channelId, threadRootId));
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
