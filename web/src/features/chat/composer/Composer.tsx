// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fragment, type ReactNode, useId, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import type { ComposerView } from '../../slots';
import {
  type AlsoInChannel,
  AlsoInChannelNote,
  AlsoInChannelToggle,
  ComposerNotes,
  WaitingNote,
} from './ComposerNotes';
import { UnknownCommand } from './sending';
import { useDraft } from './useDraft';
import { ComposerPicker } from './ComposerPicker';
import { PriorityChosen, PriorityMenu } from '../priority';
import '../actions/messageActions.css';
import { MentionField } from './lazyParts';
import { NotAskedStatus } from '../answers';
import { QuoteDraft } from './QuoteDraft';
import { TypingLine } from '../presence';
import { ActionButton } from './ActionButton';
import { ComposerPill } from './ComposerPanel';
import { ComposerAdd } from './ComposerAdd';
import './composer.css';

/**
 * Writes a message, or a reply when `thread` names the thread's first
 * message and the channel's title. The person's send key sends
 * (`useSendKey`; on a touch screen Enter adds a line and the send button
 * sends), `@` mentions someone. The text formats as it is written and is
 * sent as Markdown, a mention as its token; selected text shows the
 * format bar (FormatBubble).
 * One pill at every width, as the phone chat apps have it: "+" with the
 * tools that add to the message, the text, which grows to six lines on a
 * phone and twelve at a desk, the smiley's picker (emoji and GIFs), and
 * the action button (ActionButton). What is set for the next message (a
 * time to send later, the priority, files) shows as chips above it. Who
 * else types floats above the pill; a reply's "also in the channel" is a
 * toggle in the pill, beside the picker, and says so above it while on.
 * The assistants a sent message named but did not ask go to the notice
 * at it (`notAsked.ts`) and to a status line here. A
 * message chosen to quote shows above the text and goes with it
 * (`quoteMessage`); the up arrow in an empty text edits one's newest
 * message here. What other features add comes from their composer
 * actions (src/features/slots/), each in its place.
 */
export function Composer({
  channelId,
  place,
  thread,
}: {
  channelId: string;
  /** Where the message goes, for the label: "#general", "Bob", "the thread". */
  place: string;
  /** A reply's thread; alsoInChannel false where the caller may reply
   * but not post in the channel (an announcement channel's reader). */
  thread?: { rootId: string; channelTitle: string; alsoInChannel?: boolean };
}) {
  const id = useId();
  const d = useDraft({ channelId, threadRootId: thread?.rootId, fieldId: id, name: place });
  if (d.views.some((v) => v.ready === false)) return null;
  const also: AlsoInChannel | undefined =
    thread && thread.alsoInChannel !== false && !d.sealed && !d.views.some((v) => v.threadOnly)
      ? { channelTitle: thread.channelTitle, on: d.alsoInChannel, onChange: d.setAlsoInChannel }
      : undefined;

  return (
    <form
      className="composer"
      // A receipt at the bottom stands above the composer and its Send.
      data-toasts-above=""
      {...Object.assign({}, ...d.views.map((v) => v.form ?? {}))}
      onSubmit={(event) => {
        event.preventDefault();
        d.send();
      }}
    >
      <TypingLine channelId={channelId} {...(thread ? { threadRootId: thread.rootId } : {})} />
      {parts(d.views, (v) => v.top)}
      {d.out.quoting && <QuoteDraft message={d.out.quoting} onDrop={d.out.dropQuote} />}
      {also && <AlsoInChannelNote also={also} />}
      <WaitingNote waiting={d.out.waiting} />
      <ComposerBox
        d={d}
        id={id}
        place={place}
        channelId={channelId}
        reply={thread !== undefined}
        also={also}
      />
      <ComposerNotes
        hints={parts(d.views, (v) => v.hint)}
        sendError={d.out.error ?? d.views.find((v) => v.error)?.error ?? null}
        notes={parts(d.views, (v) => v.notes)}
      />
      <UnknownCommand name={d.unknown.name} close={d.unknown.close} send={d.unknown.send} />
      <NotAskedStatus ids={d.unanswered} />
      {parts(d.views, (v) => v.below)}
    </form>
  );
}

/** The actions' parts at one place, in their order. */
function parts(views: readonly ComposerView[], part: (view: ComposerView) => ReactNode) {
  return views.map((view, i) => <Fragment key={i}>{part(view)}</Fragment>);
}

/** The box: the priority chosen, then the pill, one row at every width: "+", whose panel holds
 * the tools, the text, which grows with what is written, the emoji, and
 * the action button. */
function ComposerBox({
  d,
  id,
  place,
  channelId,
  reply,
  also,
}: {
  d: ReturnType<typeof useDraft>;
  id: string;
  place: string;
  channelId: string;
  /** A reply in a thread, which takes no priority. */
  reply: boolean;
  /** A reply that may go to the channel too. */
  also: AlsoInChannel | undefined;
}) {
  const { t } = useTranslation();
  const editor = d.editor;
  const state = { files: d.files };
  const pill = useRef<HTMLDivElement>(null);
  return (
    <>
      <div className="composer-chips">
        {parts(d.views, (v) => v.chip?.(state))}
        <PriorityChosen
          value={d.sealed ? undefined : d.priority}
          onClear={() => {
            d.setPriority(undefined);
          }}
        />
        {parts(d.views, (v) => v.above)}
      </div>
      {d.sendBlocked && (
        <p id={`${id}-blocked`} className="composer-chip-note">
          {t(`chat.composer.blocked.${d.sendBlocked}`, { action: d.sendAs?.label })}
        </p>
      )}
      <div className="composer-pill" ref={pill}>
        <ComposerPill value={pill}>
          <ComposerAdd editor={editor} marked={d.sealed ? undefined : d.priority?.level}>
            <ComposerTools d={d} reply={reply} />
          </ComposerAdd>
          <MentionField
            id={id}
            channelId={channelId}
            label={t('chat.composer.label', { place })}
            placeholder={
              d.views.find((v) => v.placeholder)?.placeholder ?? t('chat.composer.label', { place })
            }
            value={d.text}
            rows={1}
            onChange={d.setText}
            onEditor={d.setEditor}
            commands={d.views.find((v) => v.completion)?.completion}
            onKeyDown={d.onKey}
          />
          {also && <AlsoInChannelToggle also={also} />}
          <ComposerPicker
            editor={editor}
            tabs={d.views.flatMap((v) => (v.pickerTab ? [v.pickerTab] : []))}
          />
          <ActionButton d={d} id={id} />
        </ComposerPill>
      </div>
    </>
  );
}

/** The order of the priority among the actions' tools (buttonOrder). */
const priorityOrder = 30;

/** The tools of the "+", in their order: what the actions add, with the
 * priority among them. An end-to-end encrypted channel's message carries
 * its text and files only (sealing.ts), so it takes no priority. */
function ComposerTools({ d, reply }: { d: ReturnType<typeof useDraft>; reply: boolean }) {
  const state = { files: d.files };
  const tools = d.views
    .filter((v) => v.button)
    .map((v, i) => ({ order: v.buttonOrder ?? 100, key: String(i), node: v.button?.(state) }));
  if (!reply && !d.sealed)
    tools.push({
      order: priorityOrder,
      key: 'priority',
      node: <PriorityMenu value={d.priority} onChange={d.setPriority} />,
    });
  tools.sort((a, b) => a.order - b.order);
  return tools.map((tool) => <Fragment key={tool.key}>{tool.node}</Fragment>);
}
