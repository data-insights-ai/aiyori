// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The composer's contract with the actions that plug into it
// (composerActions): what it offers them and what each adds, in its place.
import type { DOMAttributes, ReactNode, RefObject } from 'react';

import type { components } from '../../api/schema.gen';

/** What the `/` menu suggests for a text: commands, and how taking one
 * changes the text. */
export interface SlashSuggestion {
  items: { value: string; label: string; meta: string }[];
  apply: (name: string) => { text: string; caret: number };
}

/** The composer's `/` menu: its name, what the live region says of its
 * size, and the commands that complete a text. */
export interface SlashCompletion {
  label: string;
  count: (n: number) => string;
  suggest: (text: string) => SlashSuggestion | undefined;
}

/** A command the browser runs itself, by name: its arguments, and what
 * to call once done. */
export type LocalCommand = (args: string, onDone: () => void) => void;

/** What the composer offers the actions that plug into it. */
export interface ComposerContext {
  channelId: string;
  threadRootId: string | undefined;
  /** The text field's id, for parts that point at it. */
  fieldId: string;
  /** The text as it would be sent: Markdown, mentions as their tokens. */
  text: string;
  /** Replaces the text without telling the others one types (a saved
   * draft coming back). */
  replaceText: (text: string) => void;
  /** Replaces the text as one step the person can undo, as if typed: an
   * assistant's revision of the draft. */
  revise: (text: string) => void;
  /** Takes the newest step of the text back, as Ctrl+Z does: a revision
   * the person does not want. */
  undo: () => void;
  /** Starts a piece of text at the caret that `set` replaces as it grows
   * (dictated words, interim first, then final), apart from the text
   * before it by a space; typing elsewhere meanwhile moves it along. */
  insertion: () => Insertion;
  alsoInChannel: boolean;
  /** The priority chosen for a new message (not a reply), if any. */
  priority: components['schemas']['MessagePriority'] | undefined;
  /** Whether Send sends out of Aiyori now (an email, `SendAs.external`):
   * what only Aiyori shows (a GIF) is not offered then. */
  external: boolean;
  /** A command another action runs (`/remind`, `/gif`), looked up when
   * it runs; null while that action withholds it (`localCommands`). */
  localCommand: (name: string) => LocalCommand | null | undefined;
  /** Whether messages sent from here are still on their way. */
  sending: boolean;
  /** What is written at this place, also once the composer is gone. */
  kept: KeptText;
}

/** The text of a composer's place beyond the composer: the person may
 * leave while a message is on its way, and one that fails gives its text
 * back there. */
export interface KeptText {
  /** The text in the field now. */
  text: () => string;
  replace: (text: string) => void;
  /** The text in the field, after what the server has not taken yet. */
  unsent: () => string;
  /** Resolves once no message from here is on its way. */
  settled: () => Promise<void>;
}

/** A piece of the text an action writes as it comes (ComposerContext.insertion). */
export interface Insertion {
  set: (text: string) => void;
  /** Lets it go: the text stays, and the next one starts at the caret. */
  end: () => void;
}

/** The draft as the composer's parts render it. */
export interface ComposerState {
  /** Files the draft sends. */
  files: number;
}

/** What one action adds to the composer, each in its place. */
export interface ComposerView {
  /** False holds the composer back until it is known (the `/` menu). */
  ready?: boolean;
  /** Sending waits while true, and the send button is busy. */
  busy?: boolean;
  /** Sent with the message; files make a draft worth sending. */
  attachmentIds?: readonly string[];
  /** Markdown sent after the text (a chosen GIF); like files, it makes a
   * draft worth sending. */
  markdown?: string | undefined;
  /** Runs instead of posting, when the text is this action's (a command);
   * true when it took the text. Not for a quote. */
  intercept?: (markdown: string, clear: () => void) => boolean;
  /** Runs first when the person sends: 'hold' keeps the message back (a
   * recording still to be written into the draft, which the person then
   * sends); 'later' sends it on the next render, once the action settled
   * the text (dictation's guesses dropped). */
  beforeSend?: () => 'hold' | 'later';
  /** As the message leaves, after the draft was emptied: what this action
   * added goes with it. */
  onSent?: () => void;
  /** Asked before the draft empties: what gives this action's part back
   * should the message not be sent, unless something newer took its place;
   * it may run after the composer is gone. */
  restore?: () => () => void;
  onClear?: () => void;
  /** Commands the browser runs itself, by name; null withholds one for
   * now (`/gif` while Send sends an email): it leaves the `/` menu, and a
   * text that starts with it is sent as written. */
  localCommands?: Partial<Record<string, LocalCommand | null>>;
  completion?: SlashCompletion;
  /** Handlers on the composer's form (dropping files). */
  form?: Partial<Pick<DOMAttributes<HTMLFormElement>, 'onDragOver' | 'onDragLeave' | 'onDrop'>>;
  /** Above the quote (a command's private answer), between the quote and
   * the text (pending files), a tool in the "+" (attaching, sending later),
   * under the text before what went wrong (a hint), merged into the send
   * error, after it, and below the composer (`/gif`'s search). */
  top?: ReactNode;
  above?: ReactNode;
  button?: (state: ComposerState) => ReactNode;
  /** Where `button` stands in the "+", lowest first: what adds content
   * (files) below 30, the priority, the composer's own, at 30, what
   * works on the draft (draft help) above it. */
  buttonOrder?: number;
  hint?: ReactNode;
  error?: Error | null;
  notes?: ReactNode;
  below?: ReactNode;
  /** A tab of the picker the smiley opens, after Emoji (GIF). */
  pickerTab?: PickerTab;
  /** A chip above the text for what is set (send later's time), before
   * the priority's and the files. */
  chip?: (state: ComposerState) => ReactNode;
  /** What the action button is while the draft is empty (Dictate), and
   * stays, pressed, while it is on. */
  emptyAction?: EmptyAction;
  /** While set, the action button does this instead of sending now. */
  sendAs?: SendAs;
  /** The text's placeholder instead of the place (whom an email goes to). */
  placeholder?: string;
  /** True keeps a reply in its thread: "Also send to the channel" hides
   * (a reply by email, which posts in the thread alone). */
  threadOnly?: boolean;
  /** The menu a right-click or a long press on Send opens (send later's
   * times), with Send as its trigger. */
  sendMenu?: (menu: SendMenu) => ReactNode;
}

/** What the composer's action button does instead of sending now
 * (scheduling): its name and icon, and the sending of the text with its
 * files; the draft empties as it starts and comes back when it fails. It
 * is off while the draft quotes a message or has no text. */
export interface SendAs {
  label: string;
  icon: ReactNode;
  /** True for a send that leaves Aiyori (an email): the button has its
   * own accent, so it is never taken for posting. */
  external?: boolean;
  send: (draft: { markdown: string; attachmentIds: string[] }) => Promise<unknown>;
}

/** The action button's other job while there is nothing to send
 * (dictation). Without one the empty draft's button is Send, disabled. */
export interface EmptyAction {
  label: string;
  icon: ReactNode;
  /** Its tooltip and description: what it does and where the words go. */
  title: string;
  /** Pressed (aria-pressed), and kept while the draft fills. */
  on: boolean;
  press: () => void;
}

/** A menu around the action button, opened by the composer. */
export interface SendMenu {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  trigger: (props: { ref: (node: HTMLButtonElement | null) => void }) => ReactNode;
  /** The composer's pill, which the menu opens against. */
  anchor: RefObject<HTMLElement | null>;
}

/** A tab of the composer's picker: its name, and its panel, which calls
 * `done` once it did its work, closing the picker. */
export interface PickerTab {
  /** Kept in the browser as the tab used last. */
  id: string;
  label: string;
  panel: (p: { done: () => void }) => ReactNode;
}

/** An action of the composer: a hook it calls on every render, in the
 * features' order, with what the composer offers. It comes in its own
 * chunk; the signed-in frame loads it with the other parts. */
export type ComposerAction = (context: ComposerContext) => ComposerView;
