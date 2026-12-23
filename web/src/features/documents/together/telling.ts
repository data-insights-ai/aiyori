// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { EditorState } from '@tiptap/pm/state';

import { standingOf, toConfirmed } from './state';

/** Where a person is, as the server takes it; without a selection they
 * left the text. */
export interface Place {
  version: number;
  selection?: { anchor: number; head: number };
}

/** The shortest time between two places told, as the server allows. */
export const tellEvery = 1000;
/** While the person stays in the text they are told of again this often,
 * so others may forget one who is gone without a word. */
export const tellAgain = 15_000;
/** How long a caret shows without news of its person. */
export const shownFor = 40_000;

/** Tells the others where this person is: at once, then at most once a
 * second, the last place always. */
export class Telling {
  #timer: ReturnType<typeof setTimeout> | undefined;
  #last = Number.NEGATIVE_INFINITY;
  #inside = false;
  /** The others are still to hear that this person left. */
  #leaving = false;

  constructor(
    private readonly state: () => EditorState | undefined,
    private readonly tell: (place: Place) => void,
  ) {}

  /** The selection or the text changed while the person is in it. */
  moved() {
    this.#inside = true;
    this.#wait(Math.max(0, this.#last + tellEvery - Date.now()));
  }

  left() {
    if (!this.#inside) return;
    this.#inside = false;
    this.#leaving = true;
    this.#wait(Math.max(0, this.#last + tellEvery - Date.now()));
  }

  close() {
    clearTimeout(this.#timer);
    if (!this.#inside && !this.#leaving) return;
    this.#inside = false;
    this.#say();
  }

  #wait(ms: number) {
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => {
      this.#say();
      if (this.#inside) this.#wait(tellAgain);
    }, ms);
  }

  #say() {
    const state = this.state();
    if (!state) return;
    this.#last = Date.now();
    this.#leaving = false;
    const { version } = standingOf(state);
    const { anchor, head } = state.selection;
    this.tell(
      this.#inside
        ? {
            version,
            selection: { anchor: toConfirmed(state, anchor), head: toConfirmed(state, head) },
          }
        : { version },
    );
  }
}
