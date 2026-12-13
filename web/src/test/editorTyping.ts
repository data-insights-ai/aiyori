// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

/** A message field's editor: its element knows its editor (Tiptap). */
type EditorElement = HTMLElement & {
  editor?: { commands: { focus: (at: 'end') => boolean } };
};

// One key of user-event's keyboard syntax: a literal brace or bracket, a
// key ("{Enter}", "{Shift>}") or code ("[KeyA]") in them, or a character.
const keys = /\{\{|\[\[|\{[^}]*\}|\[[^\]]*\]|./gsu;

/**
 * Typing into a message field (an editor, contenteditable) goes on where
 * the person was: a field that has the focus keeps its caret, one that
 * gets it has the caret at its end, as a person clicking after the text
 * would. user-event's click on a contenteditable cannot place the caret
 * without layout, so jsdom would put it at the start.
 *
 * Each key's change is rendered, effects and all, before the next key and
 * before typing ends, as a browser renders an input before the next one
 * comes. The editor reads a typed character from the DOM a microtask
 * later, outside user-event's act, and React would render it whenever its
 * scheduler gets to it: on a busy machine after the next key (Enter sent
 * the text without its last letter) or after the test went on.
 */
export function typeIntoEditorsAtTheirCaret() {
  const type = userEvent.type.bind(userEvent);
  Object.assign(userEvent, {
    type: async (element: Element, text: string, options?: Parameters<typeof type>[2]) => {
      const editor = (element as EditorElement).editor;
      if (!editor) return type(element, text, options);
      if (document.activeElement !== element) {
        // The command focuses in the next frame; the keys come now.
        (element as HTMLElement).focus();
        editor.commands.focus('end');
      }
      // One session, so a key held ("{Shift>}") stays held for the next.
      const user = userEvent.setup();
      for (const key of text.match(keys) ?? []) {
        await act(() => user.keyboard(key));
      }
    },
  });
}
