// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { useEditor } from '@tiptap/react';
import { useBlocker } from '@tanstack/react-router';
import { useCallback, useEffect, useLayoutEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Declined } from '../../../api/problem';
import { useTopic } from '../../../realtime/useTopic';
import type { RealtimeEvent } from '../../../realtime/contract';
import { type CaretText } from '../../chat/composer/editor';
import { documentCalls, type DocumentWithText } from '../queries';
import {
  caretLeft,
  caretNews,
  fromServer,
  type Kept,
  resume,
  sendLeft,
  Session,
  type Shelf,
  shownFor,
  type Standing,
  standingOf,
  takeLeft,
  Telling,
  type Wire,
} from '../together';
import { documentExtensions, renameMentions } from './extensions';
import { useAsNew } from './useAsNew';

/** A document its members' devices read instead of the server. */
export interface SealedText {
  wire: Wire;
  /** Says where to read the text on screen, until called back. */
  shows: (text: () => Editor['state']['doc']) => () => void;
  /** Tells of each version this device takes in, and whether one may write
   * on it. */
  follow: (listener: (version: number, writable: boolean) => void) => () => void;
  /** What closed tabs left, and the server for it. */
  takeLeft: (until: AbortSignal) => Promise<Shelf | undefined>;
  wireOf: (shelf: Shelf) => Promise<Wire>;
}

interface Given {
  document: Pick<DocumentWithText, 'id' | 'channelId' | 'version' | 'content'>;
  sealed?: SealedText | undefined;
  shelf: Shelf;
  me: string;
  editable: boolean;
  /** Its title now. */
  title: string;
  nameOf: (id: string) => string;
  onKey: (event: KeyboardEvent) => boolean;
  onLink: () => void;
  onComment: (messageId: string) => void;
  /** Who is signed in now. */
  signedIn: () => string | undefined;
}

interface Props extends Given {
  label: string;
  placeholder: string;
}

/**
 * The editor of one document, connected: what the person writes goes to
 * the server (Session), what others write comes in by the channel's events,
 * and so do their carets, while this person's is told to them (Telling).
 */
export function useDocumentEditor(given: Given) {
  const { t } = useTranslation();
  const p: Props = {
    ...given,
    label: t('documents.text', { title: given.title }),
    placeholder: given.editable ? t('documents.placeholder') : t('documents.empty'),
  };
  const [live] = useState(() => new Live(p));
  useLayoutEffect(() => {
    live.renew(p);
  });
  const [standing, setStanding] = useState<Standing>('saved');
  const [caret, setCaret] = useState<{ at: CaretText | undefined; typed: number }>({
    at: undefined,
    typed: 0,
  });
  const [options] = useState(() =>
    live.options((at, typed) => {
      setCaret((c) => ({ at, typed: typed ? c.typed + 1 : c.typed }));
    }),
  );
  const editor: Editor = useEditor(options);
  useEffect(() => live.connect(editor, setStanding), [live, editor]);
  const ended =
    standing === 'refused' ||
    standing === 'outdated' ||
    standing === 'behind' ||
    standing === 'gone';
  const editable = p.editable && !ended;
  useEffect(() => {
    live.setEditable(editor, editable);
  }, [live, editor, editable, p.label]);
  // Within the app a page that closes still sends what it can (Session).
  const leaving = useBlocker({
    // What opens beside the text leaves it open.
    shouldBlockFn: ({ current, next }) =>
      current.pathname !== next.pathname &&
      (standing === 'offline' || standing === 'held') &&
      live.atRisk(),
    enableBeforeUnload: () => live.atRisk(),
    withResolver: true,
  });
  useEffect(() => {
    renameMentions(editor, p.nameOf);
  });
  useTopic(
    `channel:${p.document.channelId}`,
    useCallback(
      (event: RealtimeEvent) => {
        live.hear(event);
      },
      [live],
    ),
  );
  const asNew = useAsNew(editor, given, () => {
    live.handOver();
  });
  return {
    editor,
    standing,
    caret,
    editable,
    leaving,
    // Only for who may write, and only where the server may read the text
    // the new document starts with.
    asNew: given.editable && !given.sealed ? asNew : undefined,
  };
}

/** What lives as long as the editor, outside React's renders. */
class Live {
  #editor: Editor | undefined;
  /** What this device kept, which each editor made of it starts with. */
  #kept: Kept | undefined;
  #session: Session | undefined;
  #telling: Telling | undefined;
  readonly #forget = new Map<string, ReturnType<typeof setTimeout>>();

  /** Off for good once the server refused what another tab left: only the
   * page opened with it can say so. */
  #sendingLeft = false;
  /** Whom the editor was opened for, and what this device keeps for them:
   * a last render may already carry the next person's. */
  readonly #person: string;
  readonly #shelf: Shelf;
  private editable: boolean;

  constructor(private props: Props) {
    this.editable = props.editable;
    this.#person = props.me;
    this.#shelf = props.shelf;
  }

  /** What someone wrote is never sent as the next one's, nor kept on the
   * device once their entries are gone from it. */
  #stillMe = () => this.props.signedIn() === this.#person;

  setEditable(editor: Editor, editable: boolean) {
    this.editable = editable;
    // Also writes the text's attributes anew.
    if (!editor.isDestroyed) editor.setEditable(editable, false);
  }

  /** Takes the props of the latest render. */
  renew(props: Props) {
    this.props = props;
  }

  options(onCaret: (at: CaretText | undefined, typed: boolean) => void) {
    const { document } = this.props;
    // Also for someone who may only read by now: the server refuses the
    // edits then, and they learn of it and can copy them.
    const kept = this.#shelf.get();
    this.#kept = kept;
    const start = kept
      ? { version: kept.version, content: kept.confirmed as Record<string, unknown> }
      : { version: document.version, content: document.content ?? {} };
    return {
      extensions: documentExtensions({
        start,
        channelId: document.channelId,
        placeholder: () => this.props.placeholder,
        nameOf: (id) => this.props.nameOf(id),
        onCaret,
        onKey: (event) => this.props.onKey(event),
        onLink: () => {
          this.props.onLink();
        },
        onComment: (messageId) => {
          this.props.onComment(messageId);
        },
      }),
      content: start.content,
      editable: this.props.editable,
      immediatelyRender: true as const,
      // The base rules come from editor.css: the CSP refuses inline <style>.
      injectCSS: false,
      editorProps: {
        attributes: () => ({
          class: 'document-text md',
          role: 'textbox',
          'aria-multiline': 'true',
          'aria-label': this.props.label,
          'aria-autocomplete': 'list',
          spellcheck: 'true',
          // Who only reads reaches the text with the keyboard too.
          ...(this.editable ? {} : { 'aria-readonly': 'true', tabindex: '0' }),
        }),
        handleDOMEvents: {
          compositionend: () => {
            // After the editor read the composed word.
            setTimeout(() => this.#session?.composed(), 0);
            return false;
          },
        },
      },
    };
  }

  connect(editor: Editor, onStanding: (standing: Standing) => void) {
    const { id } = this.props.document;
    const { sealed } = this.props;
    const wire = this.#mine(sealed?.wire ?? plainWire(id));
    const shelf = this.#shelf;
    if (this.#editor !== editor && this.#kept)
      editor.view.dispatch(resume(editor.state, this.#kept));
    // React's development remount: the session just closed goes on here.
    else this.#session?.cancel();
    this.#editor = editor;
    const view = () => (editor.isDestroyed ? undefined : editor.view);
    const session = new Session(view, wire, this.#guarded(shelf), (standing) => {
      onStanding(standing);
      if (standing === 'saved') void this.#sendLeft();
    });
    const telling = new Telling(
      () => view()?.state,
      (place) => {
        // The server would read where in a sealed text someone is.
        if (!sealed) documentCalls.caret(id, place);
      },
    );
    this.#session = session;
    this.#telling = telling;
    const moved = () => {
      if (editor.isFocused && editor.isEditable) telling.moved();
    };
    const left = () => {
      telling.left();
    };
    const edited = ({ transaction }: { transaction: Parameters<typeof fromServer>[0] }) => {
      if (transaction.docChanged && !fromServer(transaction)) session.changed();
    };
    const away = () => {
      session.now();
    };
    editor.on('transaction', edited);
    editor.on('selectionUpdate', moved);
    editor.on('focus', moved);
    editor.on('blur', left);
    window.addEventListener('online', away);
    window.addEventListener('pagehide', away);
    // What came between reading the text and hearing of changes, and what
    // this device kept.
    session.heard();
    session.now();
    void this.#sendLeft();
    const unfollow = sealed?.follow((version, writable) => {
      session.heard(version);
      if (writable && session.standing === 'held') session.now();
    });
    const hidden = sealed?.shows(() => editor.state.doc);
    return () => {
      unfollow?.();
      hidden?.();
      editor.off('transaction', edited);
      editor.off('selectionUpdate', moved);
      editor.off('focus', moved);
      editor.off('blur', left);
      window.removeEventListener('online', away);
      window.removeEventListener('pagehide', away);
      telling.close();
      shelf.until(session.close());
      for (const timer of this.#forget.values()) clearTimeout(timer);
      this.#forget.clear();
    };
  }

  /** Sends nothing once someone else is signed in. */
  #mine = (wire: Wire): Wire => ({
    ...wire,
    send: (commit) => (this.#stillMe() ? wire.send(commit) : Promise.reject(new Declined())),
  });

  /** Nothing is kept once the person's entries are gone from the device. */
  #guarded = (shelf: Shelf): Shelf => ({
    ...shelf,
    put: (kept) => {
      if (this.#stillMe()) shelf.put(kept);
    },
  });

  /** Sends what tabs closed since left on this device, now that the server
   * answers. */
  async #sendLeft() {
    if (this.#sendingLeft) return;
    this.#sendingLeft = true;
    const { id } = this.props.document;
    const { sealed } = this.props;
    this.#sendingLeft = await sendLeft({
      take: sealed?.takeLeft ?? ((until) => takeLeft(this.#person, id, until)),
      wireOf: async (shelf) => this.#mine((await sealed?.wireOf(shelf)) ?? plainWire(id)),
      guarded: this.#guarded,
      // The server is away again: they stay, for the next time it answers.
    }).catch(() => false);
  }

  /** The text goes on as another document. */
  handOver() {
    this.#session?.handOver();
  }

  /** Whether there are edits that are neither sent nor kept here. */
  atRisk(): boolean {
    return this.#editor !== undefined && unsent(this.#editor) && !this.#shelf.lasting();
  }

  hear(event: RealtimeEvent) {
    if (event.type === 'resync' || event.type === 'channel.opened') this.#session?.heard();
    if (event.documentId !== this.props.document.id) return;
    if (event.type === 'document.caret') this.#caret(event);
    // A new title reaches the page by the conversation's list.
    if (event.type !== 'document.changed') return;
    if (event.change === 'deleted') this.#session?.end();
    else if (event.change === 'text' && !this.props.sealed) this.#session?.heard(event.version);
  }

  #caret(event: RealtimeEvent) {
    const { userId } = event;
    const editor = this.#editor;
    if (!userId || userId === this.#person || !editor || editor.isDestroyed) return;
    clearTimeout(this.#forget.get(userId));
    const news = caretNews(editor.state, event);
    if (news) editor.view.dispatch(news);
    this.#forget.set(
      userId,
      setTimeout(() => {
        this.#forget.delete(userId);
        if (!editor.isDestroyed) editor.view.dispatch(caretLeft(editor.state, userId));
      }, shownFor),
    );
  }
}

const plainWire = (id: string): Wire => ({
  send: ({ version, ref, steps }) =>
    documentCalls.send(id, { version, ref, steps: steps as Record<string, unknown>[] }),
  after: (version) => documentCalls.after(id, version),
});

/** Whether an editor has edits the server has not confirmed. */
export const unsent = (editor: Editor): boolean =>
  !editor.isDestroyed && standingOf(editor.state).unconfirmed.length > 0;
