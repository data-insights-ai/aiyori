// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { useEditorState } from '@tiptap/react';
import { BubbleMenu } from '@tiptap/react/menus';
import {
  LetterB,
  Code,
  Italic,
  Link,
  List,
  ListOrdered,
  type LucideIcon,
  Quote,
  SquareCode,
  Strikethrough,
} from 'lucide-react';
import { type KeyboardEvent, type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { emptyAddress, LinkForm } from './LinkForm';
import { useTouchLayout } from '../../../../ui/media';
import '../composer.css';
import './format.css';

/** A format of the bar: whether it is on at the selection, and how to
 * turn it on or off there. */
interface Format {
  name: 'bold' | 'italic' | 'strike' | 'code' | 'quote' | 'list' | 'numbered' | 'codeBlock';
  icon: LucideIcon;
  type: string;
  toggle: (editor: Editor) => void;
}

const format = (name: Format['name'], icon: LucideIcon, type: string): Format => ({
  name,
  icon,
  type,
  toggle: (e) => {
    const chain = e.chain().focus();
    if (type === 'blockquote') chain.toggleBlockquote().run();
    else if (type === 'bulletList') chain.toggleBulletList().run();
    else if (type === 'orderedList') chain.toggleOrderedList().run();
    else if (type === 'codeBlock') chain.toggleCodeBlock().run();
    else chain.toggleMark(type).run();
  },
});

const textFormats = [
  format('bold', LetterB, 'bold'),
  format('italic', Italic, 'italic'),
  format('strike', Strikethrough, 'strike'),
];
const blockFormats = [
  format('code', Code, 'code'),
  format('quote', Quote, 'blockquote'),
  format('list', List, 'bulletList'),
  format('numbered', ListOrdered, 'orderedList'),
  format('codeBlock', SquareCode, 'codeBlock'),
];
const formats = [...textFormats, ...blockFormats];

/** The format bar's link form: undefined while closed, null when Mod+K
 * asked for it (it starts with the link's address at the selection), else
 * the address typed. */
export function useLinkForm() {
  const [address, setAddress] = useState<string | null>();
  return {
    address,
    setAddress,
    ask: () => {
      setAddress(null);
    },
  };
}

/** The link form while it is asked for (useLinkForm). */
export function AskedLink({
  editor,
  link,
  allowed,
}: {
  editor: Editor;
  link: ReturnType<typeof useLinkForm>;
  allowed?: (href: string) => boolean;
}) {
  if (link.address === undefined) return null;
  return (
    <LinkForm
      editor={editor}
      address={link.address ?? String(editor.getAttributes('link').href ?? emptyAddress)}
      allowed={allowed}
      onChange={link.setAddress}
      onClose={() => {
        link.setAddress(undefined);
      }}
    />
  );
}

/**
 * The format bar of a message field: it appears while text is selected,
 * as in Notion or Apple Notes, so no toolbar stands there all the time.
 * At a desk it floats over the selection (Tiptap's BubbleMenu); on a touch
 * screen it stands docked on the field's top edge, clear of the selection
 * and of the menu iOS shows over it. A button is pressed (aria-pressed)
 * while its format is on there. It is a toolbar of one tab stop: Alt+F10
 * in the field moves into it (messageEditor's keys), the arrows move
 * along it, Escape returns to the text. Mod+K (`link.ask`) opens its link
 * form even without a selection.
 */
export function FormatBubble({
  editor,
  link,
}: {
  editor: Editor;
  link: ReturnType<typeof useLinkForm>;
}) {
  const touch = useTouchLayout();
  const linking = link.address !== undefined;
  const linked = useEditorState({ editor, selector: ({ editor: e }) => e.isActive('link') });
  const content = linking ? (
    <AskedLink editor={editor} link={link} />
  ) : (
    <Bar editor={editor} linked={linked} onLink={link.ask} />
  );
  if (touch)
    return (
      <Docked editor={editor} linking={linking}>
        {content}
      </Docked>
    );
  return (
    <BubbleMenu
      editor={editor}
      pluginKey="formatBubble"
      updateDelay={0}
      className="format-bubble"
      shouldShow={({ view, state, from, to, element }) =>
        linking ||
        ((view.hasFocus() || element.contains(document.activeElement)) && selected(state, from, to))
      }
      options={{ placement: 'top', offset: () => clearOfChips(editor), flip: false, shift: true }}
    >
      {content}
    </BubbleMenu>
  );
}

/** The bar's distance above the selection: 8px, or as much more as
 * keeps it over the chips above the pill (send later's time, the
 * priority, the files), which it would otherwise cover. */
function clearOfChips(editor: Editor): number {
  return 8 + chipsAbove(editor, editor.view.coordsAtPos(editor.state.selection.from).top);
}

/** How far the top of the chips above the pill lies above `top` (a
 * viewport coordinate); 0 without chips. */
function chipsAbove(editor: Editor, top: number): number {
  const chips = editor.view.dom.closest('form')?.querySelector('.composer-chips');
  if (!chips || chips.childElementCount === 0) return 0;
  return Math.max(0, top - chips.getBoundingClientRect().top);
}

/** Whether text is selected, not only an empty block. */
function selected(state: Editor['state'], from: number, to: number) {
  return from !== to && state.doc.textBetween(from, to).length > 0;
}

/** The bar on a touch screen: above the pill and its chips (the chips'
 * buttons stay free) while text is selected in the focused field, or the
 * focus is in the bar. A tap on it keeps the field's focus and selection. */
function Docked({
  editor,
  linking,
  children,
}: {
  editor: Editor;
  linking: boolean;
  children: ReactNode;
}) {
  const [inside, setInside] = useState(false);
  const shown = useEditorState({
    editor,
    selector: ({ editor: e }) =>
      e.isFocused && selected(e.state, e.state.selection.from, e.state.selection.to),
  });
  if (!shown && !inside && !linking) return null;
  return (
    <div
      ref={(el) => {
        const pill = el?.closest('.composer-pill');
        if (el && pill)
          el.style.setProperty(
            '--chips',
            `${String(chipsAbove(editor, pill.getBoundingClientRect().top))}px`,
          );
      }}
      className="format-bubble is-docked"
      onMouseDown={(event) => {
        if (!linking) event.preventDefault();
      }}
      onFocus={() => {
        setInside(true);
      }}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setInside(false);
      }}
    >
      {children}
    </div>
  );
}

/** The buttons, in Slack's order: text, link, then code and blocks. */
function Bar({ editor, linked, onLink }: { editor: Editor; linked: boolean; onLink: () => void }) {
  const { t } = useTranslation();
  const active = useEditorState({
    editor,
    selector: ({ editor: e }) => formats.map((f) => e.isActive(f.type)),
  });
  const button = (f: Format, i: number) => (
    <Button
      key={f.name}
      type="button"
      variant="ghost"
      size="sm"
      iconOnly
      // One tab stop, the first; the arrows move along (moveAlong).
      tabIndex={i === 0 ? 0 : -1}
      aria-label={t(`chat.format.${f.name}`)}
      aria-pressed={active[i] ?? false}
      title={t(`chat.format.${f.name}`)}
      onClick={() => {
        f.toggle(editor);
      }}
    >
      <f.icon aria-hidden />
    </Button>
  );
  return (
    <div
      role="toolbar"
      aria-label={t('chat.format.label')}
      className="format-bar"
      onKeyDown={(event) => {
        moveAlong(event, editor);
      }}
    >
      {textFormats.map(button)}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        iconOnly
        tabIndex={-1}
        aria-label={t('chat.format.link')}
        aria-pressed={linked}
        title={t('chat.format.link')}
        onClick={onLink}
      >
        <Link aria-hidden />
      </Button>
      {blockFormats.map((f, i) => button(f, textFormats.length + i))}
    </div>
  );
}

/** The arrows, Home and End move along the bar; Escape goes back to the text. */
export function moveAlong(event: KeyboardEvent<HTMLDivElement>, editor: Editor) {
  const buttons = [...event.currentTarget.querySelectorAll('button')];
  const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
  const next = {
    ArrowRight: at + 1,
    ArrowLeft: at - 1,
    Home: 0,
    End: buttons.length - 1,
  }[event.key];
  if (event.key === 'Escape') {
    event.preventDefault();
    editor.commands.focus();
    return;
  }
  if (next === undefined) return;
  event.preventDefault();
  buttons[(next + buttons.length) % buttons.length]?.focus();
}
