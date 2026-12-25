// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed document as this page has it open: one for all that shows it
// (the editor, its card, the comments), so this device answers the others
// once.
import type { RealtimeEvent } from '../../../realtime/contract';
import type { EngineOps } from '../../encryption';
import type { Document } from '../queries';
import { SealedDocument, type Shown, type Text } from '../sealed';
import { callsOf, serverOf } from './server';

export interface OpenState {
  shown: Shown;
  /** Why it could not be brought up to date. */
  error?: Error | undefined;
}

type Of = Pick<Document, 'id' | 'channelId' | 'messageId'>;

export class OpenDocument {
  readonly text: SealedDocument;
  readonly engine: EngineOps;
  /** The text on screen, with the edits not sent yet, while an editor has
   * it open. */
  onScreen: (() => Text['doc']) | undefined;
  #state: OpenState;
  #started: Promise<void> | undefined;
  #hearing: Promise<void> | undefined;
  /** The group may be in another epoch since this device looked. */
  #moved = false;
  readonly #listeners = new Set<() => void>();

  constructor(
    engine: EngineOps,
    readonly of: Of,
  ) {
    this.engine = callsOf(engine);
    this.text = this.fresh();
    this.#state = { shown: this.text.shown() };
    this.text.subscribe(() => {
      this.#set({ ...this.#state, shown: this.text.shown() });
    });
  }

  /** The document apart from what the page shows, for the edits another
   * tab left. */
  fresh(): SealedDocument {
    const { id, channelId, messageId } = this.of;
    const { engine } = this;
    return new SealedDocument({
      engine,
      channelId,
      documentId: id,
      messageId,
      server: serverOf(id),
    });
  }

  readonly state = () => this.#state;

  readonly subscribe = (listener: () => void) => {
    this.#listeners.add(listener);
    return () => {
      this.#listeners.delete(listener);
    };
  };

  /** Opens the text, once; with edits not sent yet from the text they were
   * made on, or without it where the server no longer lists what follows. */
  start(draft?: unknown): Promise<void> {
    if (draft === undefined) this.#started ??= this.#try(() => this.text.load());
    else
      this.#started = this.#try(async () => {
        await this.text.load(draft);
        if (this.text.shown().stop?.why === 'gap') await this.text.load();
      });
    return this.#started;
  }

  /** What the conversation's topic says. */
  hear(event: RealtimeEvent) {
    if (event.type === 'encryption.committed' || event.type === 'resync') this.look(true);
    if (event.type !== 'document.changed' || event.documentId !== this.of.id) return;
    if (event.change === 'deleted') this.forget();
    // This device's own entries come back as events too.
    else if (event.change !== 'text' || (event.version ?? 0) > this.#version()) this.look();
  }

  /** Brings the text up to date, once for all who heard the same. */
  look(moved = false) {
    this.#moved ||= moved;
    if (!this.#started) return;
    this.#hearing ??= Promise.resolve().then(async () => {
      this.#hearing = undefined;
      const since = this.#moved;
      this.#moved = false;
      await this.#try(() => this.text.heard(since));
    });
  }

  /** Nothing a deleted document said stays on this device. */
  forget() {
    void this.#try(() => this.text.forget());
  }

  #version = () => this.#state.shown.stood?.held.version ?? 0;

  async #try(work: () => Promise<void>) {
    try {
      await work();
      this.#set({ shown: this.text.shown() });
    } catch (e) {
      const error = e instanceof Error ? e : new Error(String(e));
      this.#set({ shown: this.text.shown(), error });
    }
  }

  #set(state: OpenState) {
    this.#state = state;
    for (const l of this.#listeners) l();
  }
}

const keyOf = (of: Pick<Of, 'id' | 'channelId'>) => `${of.channelId}:${of.id}`;

const open = new WeakMap<EngineOps, Map<string, OpenDocument>>();

/** The page's one of a document, for as long as its engine runs. */
export function openDocumentOf(engine: EngineOps, of: Of): OpenDocument {
  const all = open.get(engine) ?? new Map<string, OpenDocument>();
  open.set(engine, all);
  const known = all.get(keyOf(of)) ?? new OpenDocument(engine, of);
  all.set(keyOf(of), known);
  return known;
}

/** Erases a document the server no longer has for this person, also where
 * the page has it open. */
export function forgetSealed(engine: EngineOps, of: Pick<Of, 'id' | 'channelId'>) {
  const known = open.get(engine)?.get(keyOf(of));
  if (known) known.forget();
  else void engine.forgetDocument(of.channelId, of.id).catch(() => undefined);
}

let turn: Promise<unknown> = Promise.resolve();

/** Opens documents one after another: a list has many. */
export function startInTurn(d: OpenDocument) {
  turn = turn.then(() => d.start());
}
