// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, MenuDivider } from '@data-insights-ai/ui';
import type { ChainedCommands, Editor } from '@tiptap/core';
import { useEditorState } from '@tiptap/react';
import {
  Code,
  Heading1,
  Heading2,
  Heading3,
  Italic,
  LetterB,
  Link,
  List,
  ListChecks,
  ListOrdered,
  type LucideIcon,
  MessageSquarePlus,
  MessageSquareWarning,
  Minus,
  Quote,
  Redo2,
  SquareCode,
  Strikethrough,
  Table,
  Undo2,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { closingItem } from '../../../ui/page/menus';
import { moveAlong } from '../../chat/composer/format';
import type { LiveBlockPart } from '../../slots';
import { InsertMenu } from '../live';
import { toggleWrap } from './formats';

interface Tool {
  name: string;
  icon: LucideIcon;
  run: (chain: ChainedCommands) => ChainedCommands;
  /** What is on while the caret is in it; none for an action. */
  on?: [type: string, attrs?: Record<string, unknown>];
}

const heading = (level: 1 | 2 | 3, icon: LucideIcon): Tool => ({
  name: `heading${String(level)}`,
  icon,
  run: (c) => c.toggleHeading({ level }),
  on: ['heading', { level }],
});

const callout = { type: 'callout', attrs: { kind: 'info' } };

const tools: readonly Tool[] = [
  { name: 'undo', icon: Undo2, run: (c) => c.undoOwn() },
  { name: 'redo', icon: Redo2, run: (c) => c.redoOwn() },
  heading(1, Heading1),
  heading(2, Heading2),
  heading(3, Heading3),
  { name: 'bold', icon: LetterB, run: (c) => c.toggleBold(), on: ['bold'] },
  { name: 'italic', icon: Italic, run: (c) => c.toggleItalic(), on: ['italic'] },
  { name: 'strike', icon: Strikethrough, run: (c) => c.toggleStrike(), on: ['strike'] },
  { name: 'code', icon: Code, run: (c) => c.toggleCode(), on: ['code'] },
  { name: 'list', icon: List, run: (c) => c.toggleBulletList(), on: ['bulletList'] },
  { name: 'numbered', icon: ListOrdered, run: (c) => c.toggleOrderedList(), on: ['orderedList'] },
  { name: 'tasks', icon: ListChecks, run: (c) => c.toggleTaskList(), on: ['taskList'] },
  { name: 'quote', icon: Quote, run: (c) => toggleWrap(c, 'blockquote'), on: ['blockquote'] },
  { name: 'codeBlock', icon: SquareCode, run: (c) => c.toggleCodeBlock(), on: ['codeBlock'] },
  {
    name: 'callout',
    icon: MessageSquareWarning,
    run: (c) => toggleWrap(c, callout.type, callout.attrs),
    on: ['callout'],
  },
  { name: 'divider', icon: Minus, run: (c) => c.setHorizontalRule() },
];

/** The document's tools above its text: one tab stop, the arrows move
 * along, Escape goes back to the text. */
export function DocumentToolbar({
  editor,
  channelId,
  onInsert,
  onLink,
  onComment,
}: {
  editor: Editor;
  channelId: string;
  /** Asks what a live block shows, to insert it. */
  onInsert: (block: LiveBlockPart) => void;
  onLink: () => void;
  /** Comments on what is selected. */
  onComment: () => void;
}) {
  const { t } = useTranslation();
  const on = useEditorState({
    editor,
    selector: ({ editor: e }) => tools.map((tool) => tool.on && e.isActive(...tool.on)),
  });
  const linked = useEditorState({ editor, selector: ({ editor: e }) => e.isActive('link') });
  return (
    <div
      role="toolbar"
      aria-label={t('documents.tools.label')}
      className="document-tools"
      // The text keeps its focus and selection.
      onMouseDown={(event) => {
        event.preventDefault();
      }}
      onKeyDown={(event) => {
        // The open table menu has keys of its own.
        if (!(event.target as HTMLElement).closest('[role="menu"]')) moveAlong(event, editor);
      }}
    >
      {tools.map((tool, i) => (
        <Button
          key={tool.name}
          type="button"
          variant="ghost"
          size="sm"
          iconOnly
          tabIndex={i === 0 ? 0 : -1}
          aria-label={t(`documents.tools.${tool.name}`)}
          title={t(`documents.tools.${tool.name}`)}
          {...(on[i] === undefined ? {} : { 'aria-pressed': on[i] })}
          onClick={() => {
            tool.run(editor.chain().focus()).run();
          }}
        >
          <tool.icon aria-hidden />
        </Button>
      ))}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        iconOnly
        tabIndex={-1}
        aria-label={t('documents.tools.link')}
        title={t('documents.tools.link')}
        aria-pressed={linked}
        onClick={onLink}
      >
        <Link aria-hidden />
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        iconOnly
        tabIndex={-1}
        aria-label={t('documents.tools.comment')}
        title={t('documents.tools.comment')}
        onClick={onComment}
      >
        <MessageSquarePlus aria-hidden />
      </Button>
      <TableMenu editor={editor} />
      <InsertMenu editor={editor} channelId={channelId} onInsert={onInsert} />
    </div>
  );
}

/** Inserts a table, or changes the one the caret is in. */
function TableMenu({ editor }: { editor: Editor }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const inside = useEditorState({ editor, selector: ({ editor: e }) => e.isActive('table') });
  const item = closingItem(() => {
    setOpen(false);
  });
  const run = (change: (c: ChainedCommands) => ChainedCommands) => () => {
    change(editor.chain().focus()).run();
  };
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('documents.tools.table')}
      trigger={(props) => (
        <Button
          {...props}
          type="button"
          variant="ghost"
          size="sm"
          iconOnly
          tabIndex={-1}
          aria-label={t('documents.tools.table')}
          title={t('documents.tools.table')}
        >
          <Table aria-hidden />
        </Button>
      )}
    >
      {!inside &&
        item(
          t('documents.tools.insertTable'),
          run((c) => c.insertTable({ rows: 3, cols: 3, withHeaderRow: true })),
        )}
      {inside &&
        item(
          t('documents.tools.addRow'),
          run((c) => c.addRowAfter()),
        )}
      {inside &&
        item(
          t('documents.tools.addColumn'),
          run((c) => c.addColumnAfter()),
        )}
      {inside && <MenuDivider />}
      {inside &&
        item(
          t('documents.tools.deleteRow'),
          run((c) => c.deleteRow()),
          'danger',
        )}
      {inside &&
        item(
          t('documents.tools.deleteColumn'),
          run((c) => c.deleteColumn()),
          'danger',
        )}
      {inside &&
        item(
          t('documents.tools.deleteTable'),
          run((c) => c.deleteTable()),
          'danger',
        )}
    </Menu>
  );
}
