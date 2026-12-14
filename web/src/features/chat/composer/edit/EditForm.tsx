// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar, useKeyboardInset } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { type RefObject, useCallback, useContext, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../../ui/ErrorText';
import { frameOf } from '../../../../ui/frames';
import { MentionField, writingOn } from '../lazyParts';
import { Markdown } from '../../markdown';
import { type Message, useEditMessage } from '../..';
import { EditInView } from './editInView';
import './edit.css';

/** Edits a message in place, formatted as it shows: Enter saves (in a
 * list or code it goes on writing there, and Ctrl or Cmd+Enter saves),
 * Shift+Enter adds a line, Escape cancels. Mentions read `@Name` and stay
 * their tokens. Of a quote or forward only one's own comment is edited:
 * the quoted words stay as their author wrote them (the server refuses
 * else). */
export function EditForm({ message, onDone }: { message: Message; onDone: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const edit = useEditMessage(message.channelId);
  const [quoted, comment] = splitQuote(message);
  const [text, setText] = useState(comment);
  const form = useRef<HTMLFormElement>(null);
  const { editor, onEditor } = useStartHere(form);
  const save = () => {
    const markdown =
      quoted === undefined ? text : text.trim() === '' ? quoted : `${quoted}\n\n${text}`;
    if (markdown.trim() === '') return;
    edit.mutate({ messageId: message.id, markdown }, { onSuccess: onDone });
  };
  return (
    <form
      ref={form}
      className="msg-edit"
      onSubmit={(event) => {
        event.preventDefault();
        save();
      }}
    >
      {quoted !== undefined && (
        <div>
          <Markdown id={`${message.id}-quoted`} text={quoted} />
          <p className="msg-edit-note">{t('chat.message.quoteStays')}</p>
        </div>
      )}
      <MentionField
        id={id}
        channelId={message.channelId}
        label={t(quoted === undefined ? 'chat.message.editLabel' : 'chat.message.editComment')}
        value={text}
        rows={3}
        onEditor={onEditor}
        onChange={setText}
        onKeyDown={(event) => {
          if (event.key === 'Escape') onDone();
          if (
            event.key === 'Enter' &&
            !event.shiftKey &&
            !event.isComposing &&
            !(writingOn(editor) && !event.ctrlKey && !event.metaKey)
          ) {
            event.preventDefault();
            save();
          }
        }}
      />
      <Toolbar align="end">
        <Button variant="secondary" size="sm" type="button" onClick={onDone}>
          {t('chat.message.cancel')}
        </Button>
        <Button size="sm" type="submit" loading={edit.isPending}>
          {t('chat.message.save')}
        </Button>
      </Toolbar>
      {/* A member's message is refused only for @channel or @here. */}
      <ErrorText error={edit.error} forbidden={t('chat.mention.refused')} />
    </form>
  );
}

/** The edit starts where the person chose to edit: once the menu or the
 * action sheet that started it has closed and handed the focus back, the
 * editor takes it, the caret at the end of the text, and the message comes
 * into view (EditInView, the feed scrolls); a long one from its first
 * line at the top of the conversation, its editor scrolled to its start.
 * When the keyboard comes in on a phone, the feed shows the message from
 * its first line again, once, its editor at its start, and the editor
 * follows the caret as one types. */
function useStartHere(form: RefObject<HTMLFormElement | null>) {
  const [editor, setEditor] = useState<Editor>();
  const inView = useContext(EditInView);
  useEffect(() => {
    if (!editor) return;
    const frame = requestAnimationFrame(() => {
      editor.commands.focus('end', { scrollIntoView: false });
      const el = form.current;
      if (!el) return;
      // A long message would show its end, where the caret is.
      const long = el.clientHeight > frameOf(el).clientHeight / 2;
      if (long) editor.view.dom.scrollTop = 0;
      inView(long);
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, [editor, form, inView]);
  const { open } = useKeyboardInset();
  const shown = useRef(false);
  useEffect(() => {
    if (!open || !editor || shown.current) return;
    shown.current = true;
    // After the design system's own scroll: it queues its animation frame
    // before it tells the hooks that use it, so this one runs second, mostly
    // in the same frame. The feed scrolls to the message itself
    // (useShowEdited).
    const frame = requestAnimationFrame(() => {
      editor.view.dom.scrollTop = 0;
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, [open, editor]);
  const onEditor = useCallback((e: Editor) => {
    setEditor(e);
  }, []);
  return { editor, onEditor };
}

/** A quote's or forward's words as quoted, which stay, and the comment
 * after them, which its author edits: the text up to its first blank line,
 * which a quote never holds (the server's keepsQuote). Without a quote,
 * no quoted words and the whole text. */
function splitQuote(message: Message): [quoted: string | undefined, comment: string] {
  if (!message.quote) return [undefined, message.markdown];
  const at = message.markdown.indexOf('\n\n');
  return at < 0
    ? [message.markdown, '']
    : [message.markdown.slice(0, at), message.markdown.slice(at + 2)];
}
