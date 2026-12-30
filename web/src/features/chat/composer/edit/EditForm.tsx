// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar, useKeyboardInset } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import {
  type ComponentProps,
  type RefObject,
  useCallback,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from 'react';
import { useTranslation } from 'react-i18next';

import { composing } from '../../../../ui/composing';
import { ErrorText } from '../../../../ui/ErrorText';
import { PartBoundary } from '../../../../ui/PartBoundary';
import { frameOf } from '../../../../ui/frames';
import { readKept, useKeptState, writeKept } from '../../../../ui/keptState';
import { type WritingHelpPart, slot } from '../../../slots';
import { editHelpKey } from '../../actions';
import { MentionField, writingOn } from '../lazyParts';
import { revising } from '../revising';
import { Markdown } from '../../markdown';
import { type Message, useEditMessage } from '../..';
import { EditInView } from './editInView';
import './edit.css';

/** Edits a message in place, formatted as it shows: Enter saves (in a
 * list or code it goes on writing there, and Ctrl or Cmd+Enter saves),
 * Shift+Enter adds a line, Escape cancels. Mentions read `@Name` and stay
 * their tokens. Of a quote or forward only one's own comment is edited:
 * the quoted words stay as their author wrote them (the server refuses
 * else). The features' help to write (an agent's suggestions) stands
 * under the text. What was changed is kept while the person looks at another
 * conversation, and the focus goes back to where the edit started. */
export function EditForm({ message, onDone }: { message: Message; onDone: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const edit = useEditMessage(message.channelId);
  const [quoted, comment] = splitQuote(message);
  const kept = `edit:${message.id}`;
  const [text = comment, setText] = useKeptState<string>(kept);
  const form = useRef<HTMLFormElement>(null);
  const [helped = false, setHelped] = useKeptState<boolean>(editHelpKey(message.id));
  const { editor, onEditor } = useStartHere(form, helped);
  const done = () => {
    focusBack(form.current, message.id);
    setHelped(undefined);
    setText(undefined);
    onDone();
  };
  const save = () => {
    // One after the other: the later text must not arrive first.
    if (edit.isPending) return;
    const markdown =
      quoted === undefined ? text : text.trim() === '' ? quoted : `${quoted}\n\n${text}`;
    if (markdown.trim() === '') return;
    // Also once the person left the conversation, or it would be offered
    // again. What they typed meanwhile is still to be saved: the form stays.
    edit.mutateAsync({ messageId: message.id, markdown }).then(
      () => {
        const now = readKept(kept) as string | undefined;
        if (now === undefined || now === text) done();
      },
      () => undefined,
    );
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
          if (composing(event)) return;
          if (event.key === 'Escape') done();
          if (
            event.key === 'Enter' &&
            !event.shiftKey &&
            !(writingOn(editor) && !event.ctrlKey && !event.metaKey)
          ) {
            event.preventDefault();
            save();
          }
        }}
      />
      <EditHelp
        message={message}
        fieldId={id}
        text={text}
        {...revising(editor, setText, { text })}
        open={helped}
        onOpenChange={setHelped}
      />
      <EditButtons saving={edit.isPending} onCancel={done} />
      {/* A member's message is refused only for @channel or @here. */}
      <ErrorText error={edit.error} forbidden={t('chat.mention.refused')} />
    </form>
  );
}

function EditButtons({ saving, onCancel }: { saving: boolean; onCancel: () => void }) {
  const { t } = useTranslation();
  return (
    <Toolbar align="end">
      <Button variant="secondary" size="sm" type="button" onClick={onCancel}>
        {t('chat.message.cancel')}
      </Button>
      <Button size="sm" type="submit" loading={saving}>
        {t('chat.message.save')}
      </Button>
    </Toolbar>
  );
}

/** What the features help the text with (WritingHelpPart). */
function EditHelp({
  message,
  ...help
}: { message: Message } & Omit<ComponentProps<WritingHelpPart>, 'channelId' | 'threadRootId'>) {
  return slot('writingHelp').map((Help, i) => (
    <PartBoundary key={i}>
      <Help {...help} channelId={message.channelId} threadRootId={message.threadRootId} />
    </PartBoundary>
  ));
}

const startedAt = (messageId: string) => `edit-from:${messageId}`;

/** Notes the field an edit was started from (the up arrow in the
 * composer), which gets the focus back. */
export function editFrom(messageId: string, fieldId: string) {
  writeKept(startedAt(messageId), fieldId);
}

/** Gives the focus back as an edit ends: to the field it started from,
 * else to its message. A person whose focus is elsewhere keeps it there;
 * one on the page's body lost it to a button that was disabled. */
function focusBack(form: HTMLFormElement | null, messageId: string) {
  const from = readKept(startedAt(messageId)) as string | undefined;
  writeKept(startedAt(messageId), undefined);
  const at = document.activeElement;
  if (!form || !(form.contains(at) || at === document.body)) return;
  const field = from === undefined ? null : document.getElementById(from);
  const back = field ?? form.closest<HTMLElement>('article, li');
  back?.focus({ preventScroll: true });
}

/** The edit starts where the person chose to edit: once the menu or the
 * action sheet that started it has closed and handed the focus back, the
 * editor takes it, the caret at the end of the text, and the message comes
 * into view (EditInView, the feed scrolls); a long one from its first
 * line at the top of the conversation, its editor scrolled to its start.
 * When the keyboard comes in on a phone, the feed shows the message from
 * its first line again, once, its editor at its start, and the editor
 * follows the caret as one types. An edit that starts with the help to
 * write open leaves the focus to that. */
function useStartHere(form: RefObject<HTMLFormElement | null>, helped: boolean) {
  const [toHelp] = useState(helped);
  const [editor, setEditor] = useState<Editor>();
  const inView = useContext(EditInView);
  useEffect(() => {
    if (!editor) return;
    const frame = requestAnimationFrame(() => {
      if (!toHelp) editor.commands.focus('end', { scrollIntoView: false });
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
  }, [editor, form, inView, toHelp]);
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
